// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	sm "go.mau.fi/mautrix-signal/pkg/signalmeow"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/events"
	pb "go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/signalpb"
)

// Record the exact recipients before dispatch. A delivery receipt can arrive before Send returns.
func (e *engine) prepareGroupReceipts(id int64, chat string, group *sm.Group) error {
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("UPDATE chats SET title=? WHERE chat=?", group.Title, chat); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM group_receipts WHERE message=?", id); err != nil {
		return err
	}
	for _, member := range group.Members {
		if member.ACI != e.client.Store.ACI {
			if _, err = tx.Exec("INSERT INTO group_receipts(message,peer) VALUES(?,?)", id, member.ACI.String()); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func (e *engine) applyReceipts(ev *events.Receipt) error {
	var progress int
	var state string
	switch ev.Content.GetType() {
	case pb.ReceiptMessage_DELIVERY:
		progress, state = 1, "Delivered"
	case pb.ReceiptMessage_READ, pb.ReceiptMessage_VIEWED:
		progress, state = 2, "Read"
	default:
		return nil
	}
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	sender := ev.Sender.String()
	for _, ts := range ev.Content.GetTimestamp() {
		if _, err = tx.Exec("UPDATE messages SET state=? WHERE ours=1 AND ts=? AND chat=? AND state!='Read'", state, ts, sender); err != nil {
			return err
		}
		match, err := tx.Exec("UPDATE group_receipts SET progress=? WHERE peer=? AND progress<? AND message IN (SELECT id FROM messages WHERE ours=1 AND ts=?)", progress, sender, progress, ts)
		if err != nil {
			return err
		}
		if n, err := match.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			continue
		}
		// Only an acknowledgement from every addressed peer advances the whole group.
		_, err = tx.Exec(`UPDATE messages SET state=CASE
		   WHEN (SELECT min(progress) FROM group_receipts WHERE message=messages.id)=2 THEN 'Read'
		   ELSE 'Delivered' END WHERE ours=1 AND ts=?
		   AND EXISTS(SELECT 1 FROM group_receipts WHERE message=messages.id AND peer=?)
		   AND NOT EXISTS(SELECT 1 FROM group_receipts WHERE message=messages.id AND progress=0)`, ts, sender)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
