// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"database/sql"
	"errors"
	"strings"

	pb "go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/signalpb"

	bp "go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/backuppb"
	"google.golang.org/protobuf/proto"
)

// The upstream importer validates the archive MAC before parsing any frames.
// Its staging tables survive a crash between authentication and presentation.
func (e *engine) transfer() {
	if e.client.Store.EphemeralBackupKey != nil && e.client.Store.MediaRootBackupKey != nil {
		historyStatus("Waiting for history transfer")
		meta, err := e.client.WaitForTransfer(ctx)
		if err != nil || meta == nil || meta.Error != "" {
			historyStatus("History transfer unavailable")
			return
		}
		historyStatus("Importing linked-device history")
		if err = e.client.FetchAndProcessTransfer(ctx, meta); err != nil {
			historyStatus("History transfer failed")
			return
		}
	}
	if err := e.importHistory(); err != nil {
		historyStatus("History import incomplete")
		return
	}
	historyStatus("")
	emit("changed", nil)
}

func historyStatus(text string) { emit("historyStatus", object{"text": text}) }

const chatJoin = ` FROM signalmeow_backup_chat c JOIN signalmeow_backup_recipient r ON r.recipient_id=c.recipient_id AND r.account_id=c.account_id
 LEFT JOIN signalmeow_groups g ON g.master_key=r.group_master_key AND g.account_id=c.account_id `
const chatID = "COALESCE(r.aci_uuid,'PNI:'||r.pni_uuid,g.group_identifier)"

func (e *engine) importHistory() error {
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query("SELECT " + chatID + ",c.data" + chatJoin + "WHERE " + chatID + " IS NOT NULL")
	if err != nil {
		return err
	}
	for rows.Next() {
		var chat string
		var data []byte
		if err = rows.Scan(&chat, &data); err != nil {
			rows.Close()
			return err
		}
		var c bp.Chat
		if err = proto.Unmarshal(data, &c); err != nil {
			rows.Close()
			return err
		}
		if _, err = tx.Exec("INSERT OR IGNORE INTO chats(chat,timer) VALUES(?,?)", chat, c.GetExpirationTimerMs()/1000); err != nil {
			rows.Close()
			return err
		}
	}
	if err = closeRows(rows); err != nil {
		return err
	}
	rows, err = tx.Query("SELECT " + chatID + ",a.aci_uuid,m.data" + chatJoin + `JOIN signalmeow_backup_message m ON m.chat_id=c.chat_id AND m.account_id=c.account_id
 JOIN signalmeow_backup_recipient a ON a.recipient_id=m.sender_id AND a.account_id=m.account_id WHERE a.aci_uuid IS NOT NULL AND ` + chatID + " IS NOT NULL")
	if err != nil {
		return err
	}
	for rows.Next() {
		var chat, sender string
		var data []byte
		if err = rows.Scan(&chat, &sender, &data); err != nil {
			rows.Close()
			return err
		}
		var m bp.ChatItem
		if err = proto.Unmarshal(data, &m); err != nil {
			rows.Close()
			return err
		}
		if m.GetExpiresInMs() != 0 || m.GetViewOnceMessage() != nil || m.Sms {
			continue
		}
		body := m.GetStandardMessage().GetText().GetBody()
		var file *bp.FilePointer
		var mime string
		if sticker := m.GetStickerMessage().GetSticker(); sticker != nil {
			body = stickerLabel(sticker.GetEmoji())
			file = sticker.GetData()
			mime = stickerMime(file.GetContentType())
		} else if attachments := m.GetStandardMessage().GetAttachments(); len(attachments) != 0 {
			file = attachments[0].GetPointer()
			mime = file.GetContentType()
		}
		pointer, plainHash := historyPhoto(file, mime)
		if body == "" && pointer == nil {
			continue
		}
		ours := sender == e.client.Store.ACI.String()
		state := "History"
		var encoded []byte
		if pointer != nil {
			encoded, err = proto.Marshal(pointer)
			if err != nil {
				rows.Close()
				return err
			}
			if body == "" {
				body = "Attachment"
			}
		}
		result, err := tx.Exec("INSERT OR IGNORE INTO messages(chat,sender,ts,body,state,ours,pointer,mime) VALUES(?,?,?,?,?,?,?,?)", chat, sender, m.DateSent, body, state, ours, encoded, pointer.GetContentType())
		if err == nil && len(plainHash) != 0 {
			// A duplicate may already have a live pointer with a different digest.
			if n, _ := result.RowsAffected(); n == 1 {
				id, x := result.LastInsertId()
				if x != nil {
					rows.Close()
					return x
				}
				_, err = tx.Exec("INSERT INTO image_hash(message,plaintext) VALUES(?,?)", id, plainHash)
			}
		}
		if err != nil {
			rows.Close()
			return err
		}
	}
	if err = closeRows(rows); err != nil {
		return err
	}
	_, err = tx.Exec("DELETE FROM signalmeow_backup_message; DELETE FROM signalmeow_backup_chat; DELETE FROM signalmeow_backup_recipient")
	if err != nil {
		return err
	}
	return tx.Commit()
}
func closeRows(r *sql.Rows) error { return errors.Join(r.Err(), r.Close()) }

// A transit locator uses the same authenticated CDN download as a live attachment.
// Media-tier-only locators require a separate backup retrieval flow.
func historyPhoto(file *bp.FilePointer, mime string) (*pb.AttachmentPointer, []byte) {
	loc := file.GetLocatorInfo()
	if !strings.HasPrefix(mime, "image/") || loc.GetTransitCdnKey() == "" || loc.TransitCdnNumber == nil || loc.GetSize() > 4<<20 || len(loc.GetKey()) != 64 {
		return nil, nil
	}
	if len(loc.GetEncryptedDigest()) != 32 && len(loc.GetPlaintextHash()) != 32 {
		return nil, nil
	}
	return &pb.AttachmentPointer{
		AttachmentIdentifier: &pb.AttachmentPointer_CdnKey{CdnKey: loc.GetTransitCdnKey()},
		CdnNumber:            loc.TransitCdnNumber, Key: loc.Key, Size: &loc.Size, Digest: loc.GetEncryptedDigest(), ContentType: &mime,
	}, loc.GetPlaintextHash()
}
