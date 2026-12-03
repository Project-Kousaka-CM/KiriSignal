// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	ls "go.mau.fi/mautrix-signal/pkg/libsignalgo"
	sm "go.mau.fi/mautrix-signal/pkg/signalmeow"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/events"
	pb "go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/signalpb"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/types"
	"google.golang.org/protobuf/proto"
)

func (e *engine) schema() error {
	_, err := e.db.Exec(`CREATE TABLE IF NOT EXISTS meta(k TEXT PRIMARY KEY);
 CREATE TABLE IF NOT EXISTS chats(chat TEXT PRIMARY KEY,title TEXT NOT NULL DEFAULT '',timer INTEGER NOT NULL DEFAULT 0,changed INTEGER NOT NULL DEFAULT 0);
 CREATE TABLE IF NOT EXISTS messages(id INTEGER PRIMARY KEY AUTOINCREMENT,chat TEXT NOT NULL,sender TEXT NOT NULL,ts INTEGER NOT NULL,body TEXT NOT NULL,state TEXT NOT NULL,ours INTEGER NOT NULL,pointer BLOB,upload TEXT DEFAULT '',mime TEXT DEFAULT '',UNIQUE(chat,sender,ts));
 CREATE TABLE IF NOT EXISTS removed(chat TEXT,sender TEXT,ts INTEGER,PRIMARY KEY(chat,sender,ts));
 CREATE TRIGGER IF NOT EXISTS skip_removed BEFORE INSERT ON messages WHEN EXISTS(SELECT 1 FROM removed WHERE chat=NEW.chat AND sender=NEW.sender AND ts=NEW.ts) BEGIN SELECT RAISE(IGNORE); END;
 CREATE TABLE IF NOT EXISTS policy(chat TEXT PRIMARY KEY,blocked INTEGER,mute INTEGER);
 CREATE TABLE IF NOT EXISTS manifest(id INTEGER PRIMARY KEY,key_hash BLOB,version INTEGER,records BLOB);
 CREATE TABLE IF NOT EXISTS group_meta(chat TEXT PRIMARY KEY,want INTEGER NOT NULL,have INTEGER DEFAULT -1);
 CREATE TABLE IF NOT EXISTS members(chat TEXT,peer TEXT,role INTEGER,PRIMARY KEY(chat,peer));
 CREATE TABLE IF NOT EXISTS image_hash(message INTEGER PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE, plaintext BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS group_receipts(message INTEGER REFERENCES messages(id) ON DELETE CASCADE,peer TEXT,progress INTEGER NOT NULL DEFAULT 0,PRIMARY KEY(message,peer));
 CREATE INDEX IF NOT EXISTS outgoing_time ON messages(ts) WHERE ours=1;
 CREATE TABLE IF NOT EXISTS seen(message INTEGER PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,sent INTEGER);
 CREATE TABLE IF NOT EXISTS reactions(chat TEXT,target INTEGER,author TEXT,actor TEXT,emoji TEXT,updated INTEGER,PRIMARY KEY(chat,target,author,actor));
 CREATE TABLE IF NOT EXISTS retry_plan(message INTEGER PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,attempt INTEGER,at INTEGER);
 CREATE TABLE IF NOT EXISTS actions(message INTEGER PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,payload BLOB);
 CREATE INDEX IF NOT EXISTS history ON messages(chat,ts DESC);
 CREATE INDEX IF NOT EXISTS pending ON messages(state,id);
 UPDATE messages SET state='Check delivery' WHERE state='Sending';`)
	return err
}
func (e *engine) handle(event events.SignalEvent) bool {
	var err error
	switch ev := event.(type) {
	case *events.LoggedOut:
		emit("revoked", nil)
		os.Exit(0)
	case *events.IdentityChange:
		_, err = e.db.Exec("INSERT INTO chats(chat,changed) VALUES(?,1) ON CONFLICT(chat) DO UPDATE SET changed=1", ev.ServiceID.String())
		emit("identity", object{"chat": ev.ServiceID.String()})
	case *events.DeleteForMe:
		err = e.removeSynced(ev.SyncMessage_DeleteForMe)
	case *events.ReadSelf:
		for _, r := range ev.Messages {
			peer, x := sm.ParseStringOrBinaryUUID(r.GetSenderAci(), r.GetSenderAciBinary())
			if x != nil {
				continue
			}
			_, err = e.db.Exec("INSERT OR REPLACE INTO seen(message,sent) SELECT id,1 FROM messages WHERE sender=? AND ts=? AND ours=0", peer.String(), r.GetTimestamp())
			if err != nil {
				return false
			}
		}
	case *events.ContactList:
		e.saveContactImages(ev)
		if ev.IsFromDB {
			break
		}
		_, err = e.db.Exec("INSERT OR IGNORE INTO meta VALUES('contacts')")
	case *events.Receipt:
		err = e.applyReceipts(ev)
	case *events.ChatEvent:
		if edit, ok := ev.Event.(*pb.EditMessage); ok {
			m := edit.GetDataMessage()
			body := m.GetBody()
			if m.GetIsViewOnce() || m.GetExpireTimer() > 0 {
				body = "Private message · view on primary device"
			}
			_, err = e.db.Exec("UPDATE messages SET body=? WHERE sender=? AND chat=? AND ts=?", body, ev.Info.Sender.String(), ev.Info.ChatID, edit.GetTargetSentTimestamp())
			break
		}
		m, ok := ev.Event.(*pb.DataMessage)
		if !ok {
			return true
		}
		chat, sender := ev.Info.ChatID, ev.Info.Sender.String()
		var blocked bool
		var muted int64
		xpolicy := e.db.QueryRow("SELECT blocked,mute FROM policy WHERE chat=?", chat).Scan(&blocked, &muted)
		if xpolicy != nil && !errors.Is(xpolicy, sql.ErrNoRows) {
			return false
		}
		if blocked {
			return true
		}
		if m.GroupV2 != nil {
			if err = e.queueGroup(chat, ev.Info.GroupRevision); err != nil {
				return false
			}
		}
		tx, x := e.db.Begin()
		if x != nil {
			return false
		}
		defer tx.Rollback()
		if _, err = tx.Exec("INSERT OR IGNORE INTO chats(chat) VALUES(?)", chat); err != nil {
			return false
		}
		if m.ExpireTimer != nil || m.GetFlags()&2 != 0 {
			if _, err = tx.Exec("UPDATE chats SET timer=? WHERE chat=?", m.GetExpireTimer(), chat); err != nil {
				return false
			}
		}
		if d := m.GetDelete(); d != nil {
			err = forgetMessage(tx, chat, sender, d.GetTargetSentTimestamp())
		} else {
			body := m.GetBody()
			var pointer []byte
			mime := ""
			if r := m.GetReaction(); r != nil {
				if err = recordReaction(tx, chat, sender, m.GetTimestamp(), r); err != nil {
					return false
				}
				if tx.Commit() != nil {
					return false
				}
				emit("changed", nil)
				return true
			}
			if q := m.GetQuote(); q != nil {
				body = "↪ " + q.GetText() + "\n" + body
			}
			var a *pb.AttachmentPointer
			if sticker := m.GetSticker(); sticker != nil {
				body = stickerLabel(sticker.GetEmoji())
				a = sticker.GetData()
			} else if len(m.Attachments) > 0 {
				a = m.Attachments[0]
			}
			if a != nil {
				mime = a.GetContentType()
				if m.GetSticker() != nil {
					mime = stickerMime(mime)
				}
				pointer, err = proto.Marshal(a)
				if err != nil {
					return false
				}
				if body == "" {
					body = "Attachment"
				}
			}
			if m.GetIsViewOnce() || m.GetExpireTimer() > 0 {
				body = "Private message · view on primary device"
				pointer = nil
				mime = ""
			}
			if body != "" {
				ours := sender == e.client.Store.ACI.String()
				state := "Received"
				if ours {
					state = "Sent"
				}
				res, x := tx.Exec("INSERT OR IGNORE INTO messages(chat,sender,ts,body,state,ours,pointer,mime) VALUES(?,?,?,?,?,?,?,?)", chat, sender, m.GetTimestamp(), body, state, ours, pointer, mime)
				if x != nil {
					return false
				}
				n, _ := res.RowsAffected()
				if n == 0 && ours {
					_, err = tx.Exec("UPDATE messages SET state='Sent' WHERE chat=? AND sender=? AND ts=? AND state IN ('Sending','Check delivery')", chat, sender, m.GetTimestamp())
				}
				if err != nil || tx.Commit() != nil {
					return false
				}
				if n > 0 && !ours && muted < time.Now().UnixMilli() {
					var name string
					e.db.QueryRow("SELECT COALESCE(NULLIF(nickname,''),NULLIF(contact_name,''),NULLIF(profile_name,''),NULLIF(e164_number,''),'') FROM signalmeow_recipients WHERE aci_uuid=?", sender).Scan(&name)
					preview := body
					switch {
					case m.GetIsViewOnce():
						preview = "View-once message"
					case m.GetExpireTimer() > 0:
						preview = "Disappearing message"
					case m.GetSticker() != nil:
						preview = body
					case m.GetBody() != "":
						preview = m.GetBody()
					case strings.HasPrefix(mime, "image/"):
						preview = "Photo"
					case len(pointer) != 0:
						preview = "Attachment"
					}
					emit("incoming", object{"sender": notificationLine(name, 64), "preview": notificationLine(preview, 160)})
				}
				emit("changed", nil)
				return true
			}
		}
		if err == nil {
			err = tx.Commit()
		}
	default:
		return true
	}
	if err == nil {
		emit("changed", nil)
	}
	return err == nil
}
func stickerLabel(emoji string) string {
	if emoji = notificationLine(emoji, 16); emoji != "" {
		return "Sticker " + emoji
	}
	return "Sticker"
}

func stickerMime(mime string) string {
	if mime == "" || mime == "application/octet-stream" {
		return "image/webp"
	}
	return mime
}

func notificationLine(s string, limit int) string {
	runes := []rune(strings.Join(strings.Fields(s), " "))
	if len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return string(runes)
}

func recordReaction(tx *sql.Tx, chat, actor string, ts uint64, r *pb.DataMessage_Reaction) error {
	author, err := sm.ParseStringOrBinaryUUID(r.GetTargetAuthorAci(), r.GetTargetAuthorAciBinary())
	if err != nil {
		return err
	}
	emoji := r.GetEmoji()
	if r.GetRemove() {
		emoji = ""
	}
	_, err = tx.Exec("INSERT INTO reactions VALUES(?,?,?,?,?,?) ON CONFLICT(chat,target,author,actor) DO UPDATE SET emoji=excluded.emoji,updated=excluded.updated WHERE updated<excluded.updated", chat, r.GetTargetSentTimestamp(), author.String(), actor, emoji, ts)
	return err
}
func (e *engine) rows(event, chat, query string, args ...any) error {
	rows, err := e.db.Query(query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	names, _ := rows.Columns()
	list := []object{}
	for rows.Next() {
		values := make([]any, len(names))
		refs := make([]any, len(names))
		for i := range refs {
			refs[i] = &values[i]
		}
		if err = rows.Scan(refs...); err != nil {
			return err
		}
		o := object{}
		for i, n := range names {
			o[n] = values[i]
		}
		list = append(list, o)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	emit(event, object{"chat": chat, "rows": list})
	return nil
}

const titleExpr = "COALESCE(NULLIF(r.nickname,''),NULLIF(r.contact_name,''),NULLIF(r.profile_name,''),NULLIF(c.title,''),c.chat)"

func (e *engine) command(c command) error {
	switch c.Op {
	case "network":
		e.network.set(c.Body == "online")
		if c.Body != "online" {
			e.connected.Store(false)
			status("Offline · local messages available")
		} else {
			select {
			case e.reconnect <- struct{}{}:
			default:
			}
		}
		return nil
	case "list":
		return e.rows("list", "", "SELECT c.chat,"+titleExpr+" AS title,c.changed,(SELECT substr(body,1,140) FROM messages WHERE chat=c.chat ORDER BY ts DESC LIMIT 1) AS last FROM chats c LEFT JOIN signalmeow_recipients r ON r.aci_uuid=c.chat ORDER BY (SELECT ts FROM messages WHERE chat=c.chat ORDER BY ts DESC LIMIT 1) DESC,c.chat LIMIT 50 OFFSET ?", max(c.Before, 0))
	case "contacts":
		return e.rows("contacts", "", "SELECT aci_uuid AS chat,COALESCE(NULLIF(nickname,''),NULLIF(contact_name,''),NULLIF(profile_name,''),NULLIF(e164_number,''),aci_uuid) AS title FROM signalmeow_recipients WHERE aci_uuid IS NOT NULL AND blocked=0 UNION SELECT group_identifier,COALESCE(NULLIF(title,''),group_identifier) FROM signalmeow_groups LEFT JOIN chats ON chat=group_identifier ORDER BY title,chat LIMIT 50 OFFSET ?", max(c.Before, 0))
	case "history":
		if c.Before <= 0 {
			c.Before = 1 << 62
		}
		if c.ID <= 0 {
			c.ID = 1<<63 - 1
		}
		return e.rows("history", c.Chat, "SELECT id,ts,substr(body,1,12000) AS body,ours,state,mime,sender,COALESCE((SELECT COALESCE(NULLIF(contact_name,''),NULLIF(profile_name,'')) FROM signalmeow_recipients r WHERE r.aci_uuid=sender),sender) AS author,(SELECT group_concat(emoji,' ') FROM reactions r WHERE r.chat=m.chat AND r.target=m.ts AND r.author=m.sender AND emoji!='') AS emoji,(pointer IS NOT NULL) AS downloadable,upload FROM (SELECT * FROM messages WHERE chat=? AND (ts,id)<(?,?) ORDER BY ts DESC,id DESC LIMIT 50) m ORDER BY ts,id", c.Chat, c.Before, c.ID)
	case "media":
		if err := e.jobs.put(c); err != nil {
			emit("mediaError", object{"chat": c.Chat, "id": c.ID, "photo": c.Kind == "photo"})
		}
		return nil
	case "editGroup", "sync":
		return e.jobs.put(c)
	case "candidates":
		return e.rows("candidates", c.Chat, "SELECT aci_uuid AS peer,COALESCE(NULLIF(contact_name,''),NULLIF(profile_name,''),aci_uuid) AS title FROM signalmeow_recipients WHERE aci_uuid IS NOT NULL AND blocked=0 AND aci_uuid NOT IN (SELECT peer FROM members WHERE chat=?) ORDER BY title LIMIT 500", c.Chat)
	case "members":
		return e.rows("members", c.Chat, "SELECT COALESCE(NULLIF(r.contact_name,''),NULLIF(r.profile_name,''),m.peer) AS title,m.role,m.peer FROM members m LEFT JOIN signalmeow_recipients r ON r.aci_uuid=m.peer WHERE m.chat=? ORDER BY title", c.Chat)
	case "seen":
		return e.markSeen(c)
	case "verify":
		return e.verify(c)
	case "queue":
		if c.Chat == "" || (strings.TrimSpace(c.Body) == "" && c.File == "") || len(c.Body) > 12000 {
			return errors.New("invalid message")
		}
		if c.File != "" && (!strings.HasPrefix(c.File, "out-") || filepath.Base(c.File) != c.File) {
			return errors.New("invalid media")
		}
		tx, err := e.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err = tx.Exec("INSERT OR IGNORE INTO chats(chat) VALUES(?)", c.Chat); err != nil {
			return err
		}
		payload, err := actionPayload(tx, c)
		if err != nil {
			return err
		}
		result, err := tx.Exec("INSERT INTO messages(chat,sender,ts,body,state,ours,upload,mime) SELECT ?,?,MAX(?,COALESCE(MAX(ts),0)+1),?,'Queued',1,?,? FROM messages WHERE ours=1", c.Chat, e.client.Store.ACI.String(), time.Now().UnixMilli(), c.Body, c.File, c.Mime)
		if err != nil {
			return err
		}
		if payload != nil {
			id, err := result.LastInsertId()
			if err != nil {
				return err
			}
			if _, err = tx.Exec("INSERT INTO actions(message,payload) VALUES(?,?)", id, payload); err != nil {
				return err
			}
		}
		if err = tx.Commit(); err == nil {
			emit("queued", object{"chat": c.Chat})
			e.kick()
		}
		return err
	case "retry":
		if _, err := e.db.Exec("DELETE FROM retry_plan WHERE message=?", c.ID); err != nil {
			return err
		}
		_, err := e.db.Exec("UPDATE messages SET state='Queued' WHERE id=? AND chat=? AND state IN ('Failed','Check delivery')", c.ID, c.Chat)
		e.kick()
		return err
	case "safety":
		peer, err := ls.ServiceIDFromString(c.Chat)
		if err != nil || peer.Type != ls.ServiceIDTypeACI {
			return errors.New("not ACI")
		}
		key, err := e.client.Store.IdentityKeyStore.GetIdentityKey(ctx, peer)
		if err != nil || key == nil {
			return errors.New("identity unavailable")
		}
		pub, err := ls.DeserializePublicKey(key.TrySerialize())
		if err != nil {
			return err
		}
		f, err := ls.NewFingerprint(5200, 2, e.client.Store.ACI[:], e.client.Store.ACIIdentityKeyPair.GetPublicKey(), peer.UUID[:], pub)
		if err != nil {
			return err
		}
		digits, err := f.DisplayString()
		if err == nil {
			emit("safety", object{"chat": c.Chat, "text": digits, "key": base64.StdEncoding.EncodeToString(key.TrySerialize())})
		}
		return err

	}
	return nil
}
func (e *engine) kick() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}
func (e *engine) outbox() {
	var retry <-chan time.Time
	for {
		select {
		case <-e.wake:
		case <-retry:
		}
		retry = nil
		e.receipts()
		for e.connected.Load() {
			var c command
			var ts uint64
			var attempt int
			err := e.db.QueryRow("SELECT id,chat,body,ts,upload,mime,coalesce(attempt,0) FROM messages LEFT JOIN retry_plan ON message=id WHERE state='Queued' AND coalesce(at,0)<=? ORDER BY id LIMIT 1", time.Now().UnixMilli()).Scan(&c.ID, &c.Chat, &c.Body, &ts, &c.File, &c.Mime, &attempt)
			if err != nil {
				var next int64
				if e.db.QueryRow("SELECT min(at) FROM retry_plan JOIN messages ON id=message WHERE state='Queued'").Scan(&next) == nil {
					retry = time.After(max(time.Second, time.Until(time.UnixMilli(next))))
				}
				break
			}
			if _, err = e.db.Exec("UPDATE messages SET state='Sending' WHERE id=?", c.ID); err != nil {
				break
			}
			state := "Sent"
			if err = e.send(c, ts); err != nil {
				state = "Failed"
				if errors.Is(err, errBeforeSend) && attempt < 6 {
					wait := time.Second * time.Duration(5<<attempt)
					_, x := e.db.Exec("INSERT OR REPLACE INTO retry_plan VALUES(?,?,?)", c.ID, attempt+1, time.Now().Add(wait).UnixMilli())
					if x == nil {
						state = "Queued"
					}
				}
				if errors.Is(err, errDeliveryUnknown) {
					state = "Check delivery"
				}
			}
			if _, err = e.db.Exec("UPDATE messages SET state=? WHERE id=? AND state='Sending'", state, c.ID); err != nil {
				break
			}
			if state == "Sent" && c.File != "" {
				if os.Rename(c.File, mediaPath(c.ID)) == nil {
					trimFiles("media-*", 24<<20, mediaPath(c.ID))
				}
			}
			emit("changed", nil)
		}
	}
}

var errBeforeSend = errors.New("temporary preparation failure")
var errDeliveryUnknown = errors.New("delivery uncertain")

func (e *engine) send(c command, ts uint64) error {
	var timer, changed int
	var blocked int
	if err := e.db.QueryRow("SELECT count(*) FROM policy WHERE chat=? AND blocked=1", c.Chat).Scan(&blocked); err != nil || blocked != 0 {
		return errors.New("blocked conversation")
	}
	if err := e.db.QueryRow("SELECT timer,changed FROM chats WHERE chat=?", c.Chat).Scan(&timer, &changed); err != nil {
		return err
	}
	if timer != 0 || changed != 0 || e.client.Store.AccountRecord.GetUniversalExpireTimer() != 0 {
		return errors.New("conversation needs review")
	}
	var raw []byte
	m := new(pb.DataMessage)
	if err := e.db.QueryRow("SELECT payload FROM actions WHERE message=?", c.ID).Scan(&raw); err == nil {
		if err = proto.Unmarshal(raw, m); err != nil {
			return err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	m.Timestamp = &ts
	if m.Reaction == nil {
		m.Body = &c.Body
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	peer, peerErr := ls.ServiceIDFromString(c.Chat)
	if peerErr == nil {
		blocked, err := e.client.Store.RecipientStore.IsBlocked(ctx, peer.UUID)
		if err != nil || blocked {
			return errors.New("contact unavailable")
		}
	}
	if c.File != "" {
		var saved []byte
		if err := e.db.QueryRow("SELECT pointer FROM messages WHERE id=?", c.ID).Scan(&saved); err != nil {
			return err
		}
		a := new(pb.AttachmentPointer)
		if len(saved) > 0 {
			if err := proto.Unmarshal(saved, a); err != nil {
				return err
			}
		} else {
			fi, err := os.Stat(c.File)
			if err != nil || fi.Size() > 4<<20 {
				return errors.New("attachment unavailable")
			}
			b, err := os.ReadFile(c.File)
			if err != nil {
				return err
			}
			a, err = e.client.UploadAttachment(ctx, b)
			if err != nil {
				return errBeforeSend
			}
			a.ContentType = &c.Mime
			encoded, err := proto.Marshal(a)
			if err != nil {
				return err
			}
			if _, err = e.db.Exec("UPDATE messages SET pointer=? WHERE id=?", encoded, c.ID); err != nil {
				return err
			}
		}
		m.Attachments = []*pb.AttachmentPointer{a}
	}
	if peerErr == nil {
		res := e.client.SendMessage(ctx, peer, sm.WrapDataMessage(m))
		if !res.WasSuccessful {
			return errDeliveryUnknown
		}
		return nil
	}
	gid := types.GroupIdentifier(c.Chat)
	if _, err := gid.Bytes(); err != nil {
		return err
	}
	group, endorsement, err := e.client.RetrieveGroupByID(ctx, gid, 0)
	if err != nil {
		return errBeforeSend
	}
	allowed := false
	for _, member := range group.Members {
		var untrusted int
		if err := e.db.QueryRow("SELECT count(*) FROM signalmeow_identity_keys WHERE their_service_id=? AND trust_level='CHANGED'", member.ACI.String()).Scan(&untrusted); err != nil || untrusted != 0 {
			return errors.New("member identity needs review")
		}
		if member.ACI == e.client.Store.ACI && (!group.AnnouncementsOnly || member.Role == sm.GroupMember_ADMINISTRATOR) {
			allowed = true
		}
	}
	if !allowed || group.Terminated || group.DisappearingMessagesDuration != 0 {
		return errors.New("group unavailable")
	}
	if err = e.prepareGroupReceipts(c.ID, c.Chat, group); err != nil {
		return err
	}
	res, err := e.client.SendMessageWithGroupState(ctx, group, endorsement, sm.WrapDataMessage(m))
	if err != nil || len(res.FailedToSendTo) > 0 {
		return errDeliveryUnknown
	}
	return err
}
func mediaPath(id int64) string { return "media-" + strconv.FormatInt(id, 10) }
func (e *engine) media(c command) error {
	var p, plainHash []byte
	var mime string
	if err := e.db.QueryRow("SELECT pointer,mime,plaintext FROM messages LEFT JOIN image_hash ON message=id WHERE id=? AND chat=?", c.ID, c.Chat).Scan(&p, &mime, &plainHash); err != nil {
		return err
	}
	a := &pb.AttachmentPointer{}
	if len(p) == 0 || proto.Unmarshal(p, a) != nil || a.GetSize() > 4<<20 || (len(a.GetDigest()) != 32 && !(len(a.GetDigest()) == 0 && len(plainHash) == 32)) || len(a.GetKey()) != 64 {
		return errors.New("unsupported attachment")
	}
	path := mediaPath(c.ID)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		deadline, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		data, err := sm.DownloadAttachmentWithPointer(deadline, a, plainHash, nil)
		if err != nil {
			return err
		}
		if err = os.WriteFile("media.tmp", data, 0600); err != nil {
			return err
		}
		if err = os.Rename("media.tmp", path); err != nil {
			return err
		}
	}
	trimFiles("media-*", 24<<20, path)
	emit("media", object{"chat": c.Chat, "id": c.ID, "file": path, "mime": mime, "photo": c.Kind == "photo"})
	return nil
}
func trimFiles(pattern string, limit int64, keep string) {
	paths, _ := filepath.Glob(pattern)
	sort.Slice(paths, func(i, j int) bool {
		a, _ := os.Stat(paths[i])
		b, _ := os.Stat(paths[j])
		return a != nil && b != nil && a.ModTime().After(b.ModTime())
	})
	var size int64
	for _, p := range paths {
		fi, err := os.Stat(p)
		if err == nil {
			size += fi.Size()
			if size > limit && p != keep {
				os.Remove(p)
			}
		}
	}
}
