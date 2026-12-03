// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	sm "go.mau.fi/mautrix-signal/pkg/signalmeow"
	pb "go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/signalpb"
	"google.golang.org/protobuf/proto"
	"os"
)

func conversationKey(tx *sql.Tx, c *pb.ConversationIdentifier) string {
	if id, err := sm.ParseStringOrBinaryServiceID(c.GetThreadServiceId(), c.GetThreadServiceIdBinary()); err == nil {
		return id.String()
	}
	if gid := c.GetThreadGroupId(); len(gid) == 32 {
		return base64.StdEncoding.EncodeToString(gid)
	}
	var aci string
	if c.GetThreadE164() != "" {
		tx.QueryRow("SELECT aci_uuid FROM signalmeow_recipients WHERE e164_number=?", c.GetThreadE164()).Scan(&aci)
	}
	return aci
}
func authorKey(tx *sql.Tx, m *pb.AddressableMessage) string {
	if id, err := sm.ParseStringOrBinaryServiceID(m.GetAuthorServiceId(), m.GetAuthorServiceIdBinary()); err == nil {
		return id.String()
	}
	var aci string
	if m.GetAuthorE164() != "" {
		tx.QueryRow("SELECT aci_uuid FROM signalmeow_recipients WHERE e164_number=?", m.GetAuthorE164()).Scan(&aci)
	}
	return aci
}
func forgetMessage(tx *sql.Tx, chat, sender string, ts uint64) error {
	if chat == "" || sender == "" || ts == 0 {
		return nil
	}
	if _, err := tx.Exec("INSERT OR IGNORE INTO removed(chat,sender,ts) VALUES(?,?,?)", chat, sender, ts); err != nil {
		return err
	}
	var id int64
	var upload string
	if tx.QueryRow("SELECT id,upload FROM messages WHERE chat=? AND sender=? AND ts=?", chat, sender, ts).Scan(&id, &upload) == nil {
		os.Remove(mediaPath(id))
		os.Remove(mediaPath(id) + ".thumb")
		if upload != "" {
			os.Remove(upload)
		}
	}
	_, err := tx.Exec("DELETE FROM messages WHERE chat=? AND sender=? AND ts=?", chat, sender, ts)
	return err
}
func (e *engine) removeSynced(d *pb.SyncMessage_DeleteForMe) error {
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, set := range d.GetMessageDeletes() {
		chat := conversationKey(tx, set.GetConversation())
		for _, m := range set.GetMessages() {
			if err = forgetMessage(tx, chat, authorKey(tx, m), m.GetSentTimestamp()); err != nil {
				return err
			}
		}
	}
	for _, a := range d.GetAttachmentDeletes() {
		chat := conversationKey(tx, a.GetConversation())
		m := a.GetTargetMessage()
		var id int64
		var data []byte
		if tx.QueryRow("SELECT id,pointer FROM messages WHERE chat=? AND sender=? AND ts=?", chat, authorKey(tx, m), m.GetSentTimestamp()).Scan(&id, &data) != nil {
			continue
		}
		var p pb.AttachmentPointer
		if proto.Unmarshal(data, &p) != nil {
			continue
		}
		if (len(a.ClientUuid) > 0 && bytes.Equal(a.ClientUuid, p.ClientUuid)) || (len(a.FallbackDigest) > 0 && bytes.Equal(a.FallbackDigest, p.GetDigest())) {
			os.Remove(mediaPath(id))
			os.Remove(mediaPath(id) + ".thumb")
			if _, err = tx.Exec("UPDATE messages SET pointer=NULL,mime='' WHERE id=?", id); err != nil {
				return err
			}
		}
	}
	for _, set := range d.GetConversationDeletes() {
		chat := conversationKey(tx, set.GetConversation())
		var cutoff uint64
		for _, m := range append(set.GetMostRecentMessages(), set.GetMostRecentNonExpiringMessages()...) {
			var id int64
			if tx.QueryRow("SELECT id FROM messages WHERE chat=? AND sender=? AND ts=?", chat, authorKey(tx, m), m.GetSentTimestamp()).Scan(&id) == nil {
				cutoff = max(cutoff, m.GetSentTimestamp())
			}
		}
		if cutoff == 0 {
			continue
		}
		rows, err := tx.Query("SELECT id,upload FROM messages WHERE chat=? AND ts<=?", chat, cutoff)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			var upload string
			if err = rows.Scan(&id, &upload); err != nil {
				rows.Close()
				return err
			}
			os.Remove(mediaPath(id))
			os.Remove(mediaPath(id) + ".thumb")
			if upload != "" {
				os.Remove(upload)
			}
		}
		if err = closeRows(rows); err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT OR IGNORE INTO removed SELECT chat,sender,ts FROM messages WHERE chat=? AND ts<=?", chat, cutoff); err != nil {
			return err
		}
		if _, err = tx.Exec("DELETE FROM messages WHERE chat=? AND ts<=?", chat, cutoff); err != nil {
			return err
		}
		if set.GetIsFullDelete() {
			if _, err = tx.Exec("DELETE FROM chats WHERE chat=? AND NOT EXISTS(SELECT 1 FROM messages WHERE chat=?)", chat, chat); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
