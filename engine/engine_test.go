// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	ls "go.mau.fi/mautrix-signal/pkg/libsignalgo"
	sm "go.mau.fi/mautrix-signal/pkg/signalmeow"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/events"
	bp "go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/backuppb"
	pb "go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/signalpb"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/store"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/web"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/wspb"
	"go.mau.fi/util/dbutil"
	"google.golang.org/protobuf/proto"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}
func ptr[T any](v T) *T { return &v }
func syntheticMessage(aci uuid.UUID) *pb.ProvisionMessage {
	pair := must(ls.GenerateIdentityKeyPair())
	return &pb.ProvisionMessage{AciBinary: aci[:], AciIdentityKeyPrivate: must(pair.GetPrivateKey().Serialize()), AciIdentityKeyPublic: must(pair.GetPublicKey().Serialize()), ProvisioningCode: ptr("local-test"), ProfileKey: make([]byte, 32), AuthCredentialSalt: make([]byte, 16)}
}

// Independent primary-side implementation of the documented provisioning fixture format.
func envelope(pub, plaintext []byte) []byte {
	key := must(ecdh.X25519().GenerateKey(rand.Reader))
	shared := must(key.ECDH(must(ecdh.X25519().NewPublicKey(pub[1:]))))
	secret := must(hkdf.Key(sha256.New, shared, nil, "TextSecure Provisioning Message", 64))
	block := must(aes.NewCipher(secret[:32]))
	iv := make([]byte, 16)
	rand.Read(iv)
	pad := 16 - len(plaintext)%16
	b := append(bytes.Clone(plaintext), bytes.Repeat([]byte{byte(pad)}, pad)...)
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(b, b)
	body := append(append([]byte{1}, iv...), b...)
	mac := hmac.New(sha256.New, secret[32:])
	mac.Write(body)
	return must(proto.Marshal(&pb.ProvisionEnvelope{PublicKey: append([]byte{5}, key.PublicKey().Bytes()...), Body: append(body, mac.Sum(nil)...)}))
}
func TestProvisionCipher(t *testing.T) {
	r := must(ls.NewProvisionReceiver())
	defer r.Close()
	msg := must(proto.Marshal(syntheticMessage(uuid.New())))
	sealed := envelope(must(r.PublicKey()), msg)
	if !bytes.Equal(must(r.Decrypt(sealed)), msg) {
		t.Fatal("payload differs")
	}
	sealed[len(sealed)-1] ^= 1
	if _, err := r.Decrypt(sealed); err == nil {
		t.Fatal("modified MAC accepted")
	}
	if _, err := r.Decrypt([]byte{0}); err == nil {
		t.Fatal("malformed envelope accepted")
	}
}
func fixtureDB(t *testing.T, path string) (*sql.DB, *dbutil.Database, *store.Container) {
	t.Helper()
	db := must(sql.Open("sqlite3", path+"?_foreign_keys=on&_busy_timeout=2000&_journal_mode=WAL"))
	d := must(dbutil.NewWithDB(db, "sqlite3"))
	s := store.NewStore(d, dbutil.NoopLogger)
	if err := s.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	return db, d, s
}
func TestProvisionAndRestore(t *testing.T) {
	for _, variant := range []string{"numberless", "with-pni", "primary-id-rejected", "wrong-aci-rejected"} {
		t.Run(variant, func(t *testing.T) { verifyProvisionAndRestore(t, variant) })
	}
}
func verifyProvisionAndRestore(t *testing.T, variant string) {
	testCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	aci := uuid.New()
	peerKey := make(chan []byte, 1)
	fake := syntheticMessage(aci)
	var pni uuid.UUID
	if variant == "with-pni" {
		pni = uuid.New()
		pair := must(ls.GenerateIdentityKeyPair())
		fake.PniBinary = pni[:]
		fake.PniIdentityKeyPublic = must(pair.GetPublicKey().Serialize())
		fake.PniIdentityKeyPrivate = must(pair.GetPrivateKey().Serialize())
		fake.Number = ptr("+12025550100")
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer ws.CloseNow()
		exchange := func(id uint64, path string, body []byte) bool {
			req := web.CreateWSRequest("PUT", path, body, nil, nil)
			req.Id = &id
			if wspb.Write(testCtx, ws, &pb.WebSocketMessage{Type: pb.WebSocketMessage_REQUEST.Enum(), Request: req}) != nil {
				return false
			}
			res := new(pb.WebSocketMessage)
			return wspb.Read(testCtx, ws, res) == nil && res.GetResponse().GetStatus() == 200 && res.GetResponse().GetId() == id
		}
		switch r.URL.Path {
		case web.WebsocketProvisioningPath:
			if !exchange(1, "/v1/address", must(proto.Marshal(&pb.ProvisioningAddress{Address: ptr("fixture-address")}))) {
				t.Error("address ACK")
				return
			}
			select {
			case key := <-peerKey:
				if !exchange(2, "/v1/message", envelope(key, must(proto.Marshal(fake)))) {
					t.Error("message ACK")
				}
			case <-testCtx.Done():
				return
			}
		case web.WebsocketPath:
			m := new(pb.WebSocketMessage)
			if wspb.Read(testCtx, ws, m) != nil {
				return
			}
			var payload map[string]any
			if m.GetRequest().GetPath() != "/v1/devices/link" || json.Unmarshal(m.GetRequest().GetBody(), &payload) != nil || payload["aciSignedPreKey"] == nil || payload["aciPqLastResortPreKey"] == nil {
				t.Error("link request")
				return
			}
			res := web.CreateWSResponse(testCtx, m.GetRequest().GetId(), 200)
			reply := object{"uuid": aci, "deviceId": 2}
			switch variant {
			case "with-pni":
				if payload["pniSignedPreKey"] == nil || payload["pniPqLastResortPreKey"] == nil {
					t.Error("missing PNI prekeys")
				}
				reply["pni"] = pni
			case "primary-id-rejected":
				reply["deviceId"] = 1
			case "wrong-aci-rejected":
				reply["uuid"] = uuid.New()
			}
			res.Response.Body = must(json.Marshal(reply))
			if wspb.Write(testCtx, ws, res) != nil {
				t.Error("link reply")
			}
		default:
			t.Error("unexpected path")
		}
	}))
	defer server.Close()
	tr := server.Client().Transport.(*http.Transport).Clone()
	tr.TLSClientConfig = tr.TLSClientConfig.Clone()
	tr.TLSClientConfig.ServerName = "example.com"
	tr.TLSClientConfig.MinVersion = tls.VersionTLS13
	tr.DialContext = func(c context.Context, n, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(c, n, server.Listener.Addr().String())
	}
	previous := web.SignalHTTPClient
	web.SignalHTTPClient = &http.Client{Transport: tr}
	defer func() { web.SignalHTTPClient = previous; tr.CloseIdleConnections() }()
	path := filepath.Join(t.TempDir(), "state.db")
	db, wrapped, cont := fixtureDB(t, path)
	err := wrapped.DoTxn(testCtx, nil, func(tx context.Context) error {
		for p := range sm.PerformProvisioning(tx, cont, "KiriSignal", true) {
			switch p.State {
			case sm.StateProvisioningURLReceived:
				u := must(url.Parse(p.ProvisioningURL))
				if u.Scheme != "sgnl" || u.Query().Get("uuid") != "fixture-address" {
					return errors.New("invalid QR")
				}
				peerKey <- must(base64.StdEncoding.DecodeString(u.Query().Get("pub_key")))
			case sm.StateProvisioningDataReceived:
				return nil
			case sm.StateProvisioningError:
				return p.Err
			}
		}
		return errors.New("missing confirmation")
	})
	if variant == "wrong-aci-rejected" || variant == "primary-id-rejected" {
		if err == nil {
			t.Fatal("invalid service confirmation accepted")
		}
		db.Close()
		db, _, cont = fixtureDB(t, path)
		defer db.Close()
		if devices := must(cont.GetAllDevices(ctx)); len(devices) != 0 {
			t.Fatal("failed authorization persisted")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	db, _, cont = fixtureDB(t, path)
	defer db.Close()
	d := must(cont.DeviceByACI(ctx, aci))
	if d == nil || d.DeviceID != 2 || d.Password == "" {
		t.Fatal("secondary identity missing")
	}
	if variant == "with-pni" {
		if d.PNI != pni || d.PNIIdentityKeyPair == nil || must(d.PNIPreKeyStore.LoadSignedPreKey(ctx, 1)) == nil || must(d.PNIPreKeyStore.LoadKyberPreKey(ctx, 1)) == nil {
			t.Fatal("PNI state missing after reopen")
		}
	}
	if k, err := d.ACIPreKeyStore.LoadSignedPreKey(ctx, 1); err != nil || k == nil {
		t.Fatal("signed prekey missing")
	}
	e := &engine{db: db, wake: make(chan struct{}, 1)}
	e.client = sm.NewClient(d, zerolog.Nop(), e.handle)
	if err = e.schema(); err != nil {
		t.Fatal(err)
	}
	contact := uuid.New()
	ev := &events.ChatEvent{Info: events.MessageInfo{Sender: contact, ChatID: contact.String()}, Event: &pb.DataMessage{Body: ptr("fixture"), Timestamp: ptr(uint64(1))}}
	if !e.handle(ev) || !e.handle(ev) {
		t.Fatal("incoming event")
	}
	var n int
	if db.QueryRow("SELECT count(*) FROM messages").Scan(&n) != nil || n != 1 {
		t.Fatal("duplicate")
	}
	if err = e.command(command{Op: "queue", Chat: contact.String(), Body: "fixture reply"}); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE messages SET state='Sending' WHERE state='Queued'"); err != nil {
		t.Fatal(err)
	}
	if e.schema() != nil || db.QueryRow("SELECT count(*) FROM messages WHERE state='Check delivery'").Scan(&n) != nil || n != 1 {
		t.Fatal("interrupted send")
	}
	for _, op := range []string{"contacts", "list", "history", "members", "candidates"} {
		if err := e.command(command{Op: op, Chat: contact.String()}); err != nil {
			t.Fatalf("%s: %v", op, err)
		}
	}
	verifyHistoryImport(t, e, d, contact)
	sticker := &pb.DataMessage_Sticker{Emoji: ptr("🌿"), Data: &pb.AttachmentPointer{
		AttachmentIdentifier: &pb.AttachmentPointer_CdnKey{CdnKey: "sticker-fixture"}, Key: make([]byte, 64), Digest: make([]byte, 32), Size: ptr(uint32(50))}}
	ev.Event = &pb.DataMessage{Sticker: sticker, Timestamp: ptr(uint64(41))}
	if !e.handle(ev) || !e.handle(ev) {
		t.Fatal("sticker redelivery")
	}
	var stickerBytes []byte
	if err := db.QueryRow("SELECT pointer FROM messages WHERE ts=41 AND mime='image/webp' AND body='Sticker 🌿'").Scan(&stickerBytes); err != nil {
		t.Fatal(err)
	}
	livePointer := new(pb.AttachmentPointer)
	if proto.Unmarshal(stickerBytes, livePointer) != nil || !proto.Equal(sticker.Data, livePointer) {
		t.Fatal("live sticker pointer changed")
	}
	ev.Event = &pb.DataMessage{Sticker: sticker, Timestamp: ptr(uint64(42)), IsViewOnce: ptr(true)}
	if !e.handle(ev) || db.QueryRow("SELECT count(*) FROM messages WHERE ts=42 AND pointer IS NULL AND mime='' AND body NOT LIKE 'Sticker%'").Scan(&n) != nil || n != 1 {
		t.Fatal("private sticker retained")
	}
	r := &pb.DataMessage_Reaction{TargetAuthorAciBinary: contact[:], TargetSentTimestamp: ptr(uint64(1)), Emoji: ptr("👍")}
	ev.Event = &pb.DataMessage{Reaction: r, Timestamp: ptr(uint64(12))}
	if !e.handle(ev) || !e.handle(ev) {
		t.Fatal("reaction handling")
	}
	if db.QueryRow("SELECT count(*) FROM reactions").Scan(&n) != nil || n != 1 {
		t.Fatal("duplicate reaction")
	}
	ev.Event = &pb.DataMessage{Delete: &pb.DataMessage_Delete{TargetSentTimestamp: ptr(uint64(1))}, Timestamp: ptr(uint64(13))}
	if !e.handle(ev) {
		t.Fatal("delete handling")
	}
	ev.Event = &pb.DataMessage{Body: ptr("fixture"), Timestamp: ptr(uint64(1))}
	if !e.handle(ev) {
		t.Fatal("redelivery after delete")
	}
	if db.QueryRow("SELECT count(*) FROM messages WHERE ts=1").Scan(&n) != nil || n != 0 {
		t.Fatal("deleted message resurrected")
	}

}
func TestTransportTrust(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	for _, tc := range []struct {
		name  string
		roots *x509.CertPool
		ok    bool
	}{{"example.com", roots, true}, {"wrong.invalid", roots, false}, {"example.com", x509.NewCertPool(), false}} {
		cfg := web.SignalTLSConfig.Clone()
		cfg.RootCAs = tc.roots
		cfg.ServerName = tc.name
		conn, err := tls.Dial("tcp", srv.Listener.Addr().String(), cfg)
		if (err == nil) != tc.ok {
			t.Fatalf("unexpected trust result %s", tc.name)
		}
		if conn != nil {
			conn.Close()
		}
	}
}

func TestSessionAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ratchet")
	db, _, cont := fixtureDB(t, path)
	makeDevice := func(id int) *store.Device {
		d := &store.DeviceData{ACI: uuid.New(), ACIRegistrationID: 121 + id, DeviceID: id, ACIIdentityKeyPair: must(ls.GenerateIdentityKeyPair())}
		if err := cont.PutDevice(ctx, d); err != nil {
			t.Fatal(err)
		}
		return must(cont.DeviceByACI(ctx, d.ACI))
	}
	a, b := makeDevice(2), makeDevice(3)
	aAddr := must(a.ACIServiceID().Address(2))
	bAddr := must(b.ACIServiceID().Address(3))
	pk := sm.GeneratePreKeys(1, 1)[0]
	sk := sm.GenerateSignedPreKey(2, b.ACIIdentityKeyPair)
	pq := sm.GenerateKyberPreKeys(3, 1, b.ACIIdentityKeyPair)[0]
	for _, err := range []error{b.ACIPreKeyStore.StorePreKey(ctx, 1, pk), b.ACIPreKeyStore.StoreSignedPreKey(ctx, 2, sk), b.ACIPreKeyStore.StoreKyberPreKey(ctx, 3, pq)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	bundle := must(ls.NewPreKeyBundle(uint32(b.ACIRegistrationID), 3, 1, must(pk.GetPublicKey()), 2, must(sk.GetPublicKey()), must(sk.GetSignature()), 3, must(pq.GetPublicKey()), must(pq.GetSignature()), b.ACIIdentityKeyPair.GetIdentityKey()))
	if err := ls.ProcessPreKeyBundle(ctx, bundle, bAddr, aAddr, a.ACISessionStore, a.ACIIdentityStore); err != nil {
		t.Fatal(err)
	}
	body := []byte("offline ratchet fixture")
	sealed := must(ls.Encrypt(ctx, body, bAddr, aAddr, a.ACISessionStore, a.ACIIdentityStore))
	first := must(ls.DeserializePreKeyMessage(must(sealed.Serialize())))
	plain := must(ls.DecryptPreKey(ctx, first, aAddr, bAddr, b.ACISessionStore, b.ACIIdentityStore, b.ACIPreKeyStore, b.ACIPreKeyStore, b.ACIPreKeyStore))
	if !bytes.Equal(plain, body) {
		t.Fatal("prekey message mismatch")
	}
	db.Close()
	db, _, cont = fixtureDB(t, path)
	defer db.Close()
	a = must(cont.DeviceByACI(ctx, a.ACI))
	b = must(cont.DeviceByACI(ctx, b.ACI))
	response := must(ls.Encrypt(ctx, body, aAddr, bAddr, b.ACISessionStore, b.ACIIdentityStore))
	msg := must(ls.DeserializeMessage(must(response.Serialize())))
	if !bytes.Equal(must(ls.Decrypt(ctx, msg, bAddr, aAddr, a.ACISessionStore, a.ACIIdentityStore)), body) {
		t.Fatal("restored session mismatch")
	}
	if _, err := ls.Decrypt(ctx, msg, bAddr, aAddr, a.ACISessionStore, a.ACIIdentityStore); err == nil {
		t.Fatal("replayed ratchet message accepted")
	}
	replacement := must(ls.GenerateIdentityKeyPair()).GetIdentityKey()
	if !must(a.IdentityKeyStore.SaveIdentityKey(ctx, b.ACIServiceID(), replacement)) {
		t.Fatal("identity replacement missed")
	}
	if must(a.IdentityKeyStore.IsTrustedIdentity(ctx, b.ACIServiceID(), replacement, ls.SignalDirectionSending)) {
		t.Fatal("unreviewed replacement trusted")
	}
}
func TestOfflineWait(t *testing.T) {
	var n connectivity
	n.set(false)
	c, cancel := context.WithCancel(ctx)
	cancel()
	if !errors.Is(n.wait(c), context.Canceled) {
		t.Fatal("offline wait ignored cancellation")
	}
	done := make(chan error, 1)
	go func() { done <- n.wait(ctx) }()
	n.set(true)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("network event missed")
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestMediaIntegrityAndCache(t *testing.T) {
	t.Chdir(t.TempDir())
	db := must(sql.Open("sqlite3", "cache.db?_foreign_keys=on"))
	defer db.Close()
	e := &engine{db: db}
	if err := e.schema(); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 64)
	rand.Read(key)
	body := []byte("attachment fixture")
	iv := make([]byte, 16)
	rand.Read(iv)
	block := must(aes.NewCipher(key[:32]))
	pad := 16 - len(body)%16
	encrypted := append(bytes.Clone(body), bytes.Repeat([]byte{byte(pad)}, pad)...)
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(encrypted, encrypted)
	blob := append(iv, encrypted...)
	mac := hmac.New(sha256.New, key[32:])
	mac.Write(blob)
	blob = append(blob, mac.Sum(nil)...)
	digest := sha256.Sum256(blob)
	a := &pb.AttachmentPointer{AttachmentIdentifier: &pb.AttachmentPointer_CdnKey{CdnKey: "local"}, Key: key, Digest: digest[:], Size: ptr(uint32(len(body)))}
	old := web.SignalHTTPClient
	defer func() { web.SignalHTTPClient = old }()
	calls := 0
	web.SignalHTTPClient = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Scheme != "https" || r.URL.Path != "/attachments/local" {
			t.Error("unexpected attachment route")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(blob)), ContentLength: int64(len(blob)), Header: make(http.Header)}, nil
	})}
	res := must(db.Exec("INSERT INTO messages(chat,sender,ts,body,state,ours,pointer,mime) VALUES('peer','peer',1,'Attachment','Received',0,?,'image/png')", must(proto.Marshal(a))))
	id := must(res.LastInsertId())
	cmd := command{Chat: "peer", ID: id}
	if err := e.media(cmd); err != nil {
		t.Fatal(err)
	}
	if err := e.media(cmd); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || !bytes.Equal(must(os.ReadFile(mediaPath(id))), body) {
		t.Fatal("cached media mismatch")
	}
	os.Remove(mediaPath(id))
	// A linked-history photo can authenticate using the primary’s plaintext SHA-256.
	plain := sha256.Sum256(body)
	originalDigest := a.Digest
	a.Digest = nil
	must(db.Exec("UPDATE messages SET pointer=?", must(proto.Marshal(a))))
	must(db.Exec("INSERT INTO image_hash(message,plaintext) VALUES(?,?)", id, plain[:]))
	if err := e.media(cmd); err != nil || !bytes.Equal(must(os.ReadFile(mediaPath(id))), body) {
		t.Fatal("history photo verification", err)
	}
	os.Remove(mediaPath(id))
	plain[0] ^= 1
	must(db.Exec("UPDATE image_hash SET plaintext=?", plain[:]))
	if err := e.media(cmd); err == nil {
		t.Fatal("wrong history hash accepted")
	}
	must(db.Exec("DELETE FROM image_hash"))
	a.Digest = originalDigest
	must(db.Exec("UPDATE messages SET pointer=?", must(proto.Marshal(a))))
	blob[len(blob)-1] ^= 1
	if err := e.media(cmd); err == nil {
		t.Fatal("modified attachment accepted")
	}
	digest = sha256.Sum256(blob)
	a.Digest = digest[:]
	must(db.Exec("UPDATE messages SET pointer=?", must(proto.Marshal(a))))
	if err := e.media(cmd); err == nil {
		t.Fatal("invalid attachment MAC accepted")
	}
	if _, err := os.Stat(mediaPath(id)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unverified data committed")
	}
}

func verifyHistoryImport(t *testing.T, e *engine, d *store.Device, contact uuid.UUID) {
	t.Helper()
	recipient := &bp.Recipient{Id: 1, Destination: &bp.Recipient_Contact{Contact: &bp.Contact{Aci: contact[:]}}}
	if err := d.BackupStore.AddBackupRecipient(ctx, recipient); err != nil {
		t.Fatal(err)
	}
	if err := d.BackupStore.AddBackupChat(ctx, &bp.Chat{Id: 4, RecipientId: 1}); err != nil {
		t.Fatal(err)
	}
	msg := &bp.ChatItem{ChatId: 4, AuthorId: 1, DateSent: 21, Item: &bp.ChatItem_StandardMessage{StandardMessage: &bp.StandardMessage{Text: &bp.Text{Body: "Historical fixture"}}}}
	if err := d.BackupStore.AddBackupChatItem(ctx, msg); err != nil {
		t.Fatal(err)
	}
	loc := &bp.FilePointer_LocatorInfo{Key: make([]byte, 64), Size: 90, TransitCdnNumber: ptr(uint32(2)), TransitCdnKey: ptr("fixture"), IntegrityCheck: &bp.FilePointer_LocatorInfo_PlaintextHash{PlaintextHash: make([]byte, 32)}}
	photo := &bp.StandardMessage{Attachments: []*bp.MessageAttachment{{Pointer: &bp.FilePointer{ContentType: ptr("image/jpeg"), LocatorInfo: loc}}}}
	msg.Item = &bp.ChatItem_StandardMessage{StandardMessage: photo}
	msg.DateSent = 22
	if err := d.BackupStore.AddBackupChatItem(ctx, msg); err != nil {
		t.Fatal(err)
	}
	msg.DateSent = 23
	msg.ExpiresInMs = ptr(uint64(30000))
	if err := d.BackupStore.AddBackupChatItem(ctx, msg); err != nil {
		t.Fatal(err)
	}
	msg.ExpiresInMs = nil
	msg.DateSent = 24
	msg.Item = &bp.ChatItem_StickerMessage{StickerMessage: &bp.StickerMessage{Sticker: &bp.Sticker{
		Emoji: ptr("🌿"), Data: &bp.FilePointer{LocatorInfo: loc}}}}
	if err := d.BackupStore.AddBackupChatItem(ctx, msg); err != nil {
		t.Fatal(err)
	}
	msg.DateSent = 25
	msg.GetStickerMessage().Sticker.Data = nil
	if err := d.BackupStore.AddBackupChatItem(ctx, msg); err != nil {
		t.Fatal(err)
	}
	captureTransfer := func() []object {
		t.Helper()
		out := must(os.CreateTemp(t.TempDir(), "history-status"))
		defer out.Close()
		func() {
			old := os.Stdout
			os.Stdout = out
			defer func() { os.Stdout = old }()
			e.transfer()
		}()
		must(out.Seek(0, io.SeekStart))
		var events []object
		decoder := json.NewDecoder(out)
		for {
			var event object
			err := decoder.Decode(&event)
			if errors.Is(err, io.EOF) {
				return events
			}
			if err != nil {
				t.Fatal(err)
			}
			events = append(events, event)
		}
	}
	// Force the final staging cleanup to fail. Clearing the banner here would report
	// completion before the imported records were committed.
	must(e.db.Exec("CREATE TRIGGER abort_import BEFORE DELETE ON signalmeow_backup_message BEGIN SELECT RAISE(ABORT,'test rollback'); END"))
	events := captureTransfer()
	if len(events) != 1 || events[0]["event"] != "historyStatus" || events[0]["text"] != "History import incomplete" {
		t.Fatalf("rollback events: %v", events)
	}
	must(e.db.Exec("DROP TRIGGER abort_import"))
	events = captureTransfer()
	if len(events) != 2 || events[0]["event"] != "historyStatus" || events[0]["text"] != "" || events[1]["event"] != "changed" {
		t.Fatalf("commit events: %v", events)
	}

	var media, hash []byte
	if err := e.db.QueryRow("SELECT pointer,plaintext FROM messages JOIN image_hash ON message=id WHERE chat=? AND ts=22 AND mime='image/jpeg'", contact.String()).Scan(&media, &hash); err != nil {
		t.Fatal(err)
	}
	var photoPointer pb.AttachmentPointer
	if proto.Unmarshal(media, &photoPointer) != nil || photoPointer.GetCdnKey() != "fixture" || len(hash) != 32 {
		t.Fatal("incomplete history photo locator")
	}
	var stickerCount int
	if err := e.db.QueryRow("SELECT count(*) FROM messages JOIN image_hash ON message=id WHERE ts=24 AND mime='image/webp' AND body='Sticker 🌿' AND length(plaintext)=32 AND pointer IS NOT NULL").Scan(&stickerCount); err != nil || stickerCount != 1 {
		t.Fatal("historical sticker locator or hash lost", err)
	}
	if err := e.db.QueryRow("SELECT count(*) FROM messages WHERE ts=25 AND body='Sticker 🌿' AND pointer IS NULL").Scan(&stickerCount); err != nil || stickerCount != 1 {
		t.Fatal("missing historical sticker fallback", err)
	}
	var privateCount int
	if e.db.QueryRow("SELECT count(*) FROM messages WHERE ts=23").Scan(&privateCount) != nil || privateCount != 0 {
		t.Fatal("disappearing historical photo imported")
	}
	var n int
	if e.db.QueryRow("SELECT count(*) FROM messages WHERE chat=? AND ts=21 AND state='History'", contact.String()).Scan(&n) != nil || n != 1 {
		t.Fatal("history not materialized")
	}
	if e.db.QueryRow("SELECT count(*) FROM signalmeow_backup_message").Scan(&n) != nil || n != 0 {
		t.Fatal("history staging not released")
	}
}
func TestCoalesce(t *testing.T) {
	j := newJobs()
	c := command{Op: "media", Chat: "test", ID: 3}
	if j.put(c) != nil || j.put(c) != nil || len(j.queue) != 1 {
		t.Fatal("duplicate media job queued")
	}
}

func TestGroupReceipts(t *testing.T) {
	db, _, _ := fixtureDB(t, filepath.Join(t.TempDir(), "receipts.db"))
	defer db.Close()
	e := &engine{db: db}
	if err := e.schema(); err != nil {
		t.Fatal(err)
	}
	peer, other := uuid.New(), uuid.New()
	id := must(must(db.Exec("INSERT INTO messages(chat,sender,ts,body,state,ours) VALUES('group','self',123,'fixture','Sent',1)")).LastInsertId())
	must(db.Exec("INSERT INTO group_receipts(message,peer) VALUES(?,?),(?,?)", id, peer.String(), id, other.String()))
	ack := func(from uuid.UUID, kind pb.ReceiptMessage_Type, want string) {
		t.Helper()
		if err := e.applyReceipts(&events.Receipt{Sender: from, Content: &pb.ReceiptMessage{Type: kind.Enum(), Timestamp: []uint64{123}}}); err != nil {
			t.Fatal(err)
		}
		var state string
		if err := db.QueryRow("SELECT state FROM messages WHERE id=?", id).Scan(&state); err != nil || state != want {
			t.Fatalf("receipt state %q, want %q: %v", state, want, err)
		}
	}
	ack(uuid.New(), pb.ReceiptMessage_READ, "Sent")
	ack(peer, pb.ReceiptMessage_READ, "Sent")
	ack(peer, pb.ReceiptMessage_READ, "Sent")
	ack(other, pb.ReceiptMessage_DELIVERY, "Delivered")
	ack(other, pb.ReceiptMessage_READ, "Read")
	ack(peer, pb.ReceiptMessage_DELIVERY, "Read")
}

func TestCachedPagination(t *testing.T) {
	db, _, _ := fixtureDB(t, filepath.Join(t.TempDir(), "history.db"))
	defer db.Close()
	e := &engine{db: db}
	if err := e.schema(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 101; i++ {
		must(db.Exec("INSERT INTO chats(chat) VALUES(?)", uuid.NewString()))
		// Multiple group members can use the same millisecond timestamp.
		must(db.Exec("INSERT INTO messages(chat,sender,ts,body,state,ours) VALUES('group',?,100,'fixture','Received',0)", uuid.NewString()))
	}
	type row struct {
		ID   int64
		Ts   int64
		Chat string
	}
	page := func(c command) []row {
		t.Helper()
		out := must(os.CreateTemp(t.TempDir(), "presentation"))
		defer out.Close()
		previous := os.Stdout
		os.Stdout = out
		err := e.command(c)
		os.Stdout = previous
		if err != nil {
			t.Fatal(err)
		}
		if _, err = out.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		var event struct{ Rows []row }
		if err = json.NewDecoder(out).Decode(&event); err != nil {
			t.Fatal(err)
		}
		return event.Rows
	}
	chats := map[string]bool{}
	ids := map[int64]bool{}
	cursor := command{Op: "history", Chat: "group"}
	for offset, want := range []int{50, 50, 1} {
		contacts := page(command{Op: "list", Before: int64(offset * 50)})
		recent := page(cursor)
		if len(contacts) != want || len(recent) != want {
			t.Fatal("page length")
		}
		for _, r := range contacts {
			chats[r.Chat] = true
		}
		for _, r := range recent {
			ids[r.ID] = true
		}
		cursor.Before, cursor.ID = recent[0].Ts, recent[0].ID
	}
	if len(chats) != 101 || len(ids) != 101 || len(page(cursor)) != 0 {
		t.Fatal("missing or repeated entries")
	}
}
