// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"github.com/google/uuid"
	"os"
	"time"

	ls "go.mau.fi/mautrix-signal/pkg/libsignalgo"
	sm "go.mau.fi/mautrix-signal/pkg/signalmeow"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/events"
	pb "go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/signalpb"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/types"
	"google.golang.org/protobuf/proto"
)

func (e *engine) saveContactImages(ev *events.ContactList) {
	for _, r := range ev.Contacts {
		if len(r.ContactAvatar.Image) > 0 && len(r.ContactAvatar.Image) <= 256<<10 {
			name := "avatar-" + r.ACI.String()
			if os.WriteFile(name+".tmp", r.ContactAvatar.Image, 0600) == nil {
				os.Rename(name+".tmp", name)
			}
		}
	}
	trimFiles("avatar-*", 4<<20, "")
}
func (e *engine) queueGroup(chat string, revision uint32) error {
	_, err := e.db.Exec("INSERT INTO group_meta(chat,want) VALUES(?,?) ON CONFLICT(chat) DO UPDATE SET want=max(want,excluded.want)", chat, revision)
	if err == nil {
		select {
		case e.groups <- struct{}{}:
		default:
		}
	}
	return err
}
func (e *engine) groupWorker() {
	for range e.groups {
		for e.connected.Load() {
			var chat string
			var revision uint32
			if e.db.QueryRow("SELECT chat,want FROM group_meta WHERE have<want ORDER BY rowid LIMIT 1").Scan(&chat, &revision) != nil {
				break
			}
			c, cancel := context.WithTimeout(ctx, 45*time.Second)
			g, _, err := e.client.RetrieveGroupByID(c, types.GroupIdentifier(chat), revision)
			cancel()
			if err != nil || g.Revision < revision {
				break
			}
			tx, err := e.db.Begin()
			if err != nil {
				break
			}
			if _, err = tx.Exec("INSERT INTO chats(chat,title,timer) VALUES(?,?,?) ON CONFLICT(chat) DO UPDATE SET title=excluded.title,timer=excluded.timer", chat, g.Title, g.DisappearingMessagesDuration); err == nil {
				_, err = tx.Exec("DELETE FROM members WHERE chat=?", chat)
			}
			if err == nil {
				for _, member := range g.Members {
					if _, err = tx.Exec("INSERT INTO members VALUES(?,?,?)", chat, member.ACI.String(), member.Role); err != nil {
						break
					}
				}
			}
			if err == nil {
				_, err = tx.Exec("UPDATE group_meta SET have=? WHERE chat=?", g.Revision, chat)
			}
			if err != nil {
				tx.Rollback()
				break
			}
			if tx.Commit() != nil {
				break
			}
			emit("changed", nil)
		}
	}
}
func (e *engine) markSeen(c command) error {
	if len(c.IDs) > 50 {
		return errors.New("invalid visible range")
	}
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range c.IDs {
		if _, err = tx.Exec("INSERT OR IGNORE INTO seen(message,sent) SELECT id,0 FROM messages WHERE id=? AND chat=? AND ours=0 AND state='Received'", id, c.Chat); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err == nil {
		e.kick()
	}
	return err
}
func (e *engine) receipts() {
	if e.client.Store.AccountRecord == nil {
		return
	}
	for e.connected.Load() {
		var peer string
		if e.db.QueryRow("SELECT sender FROM seen JOIN messages ON id=message WHERE sent=0 LIMIT 1").Scan(&peer) != nil {
			return
		}
		sid, err := ls.ServiceIDFromString(peer)
		if err != nil {
			return
		}
		rows, err := e.db.Query("SELECT id,ts FROM seen JOIN messages ON id=message WHERE sent=0 AND sender=? LIMIT 64", peer)
		if err != nil {
			return
		}
		var ids []int64
		var times []uint64
		for rows.Next() {
			var id int64
			var ts uint64
			if rows.Scan(&id, &ts) != nil {
				rows.Close()
				return
			}
			ids = append(ids, id)
			times = append(times, ts)
		}
		if closeRows(rows) != nil || len(ids) == 0 {
			return
		}
		c, cancel := context.WithTimeout(ctx, 45*time.Second)
		res := e.client.SendMessage(c, sid, sm.ReadReceptMessageForTimestamps(times))
		cancel()
		if !res.WasSuccessful {
			return
		}
		tx, err := e.db.Begin()
		if err != nil {
			return
		}
		for _, id := range ids {
			if _, err = tx.Exec("UPDATE seen SET sent=1 WHERE message=?", id); err != nil {
				tx.Rollback()
				return
			}
		}
		if tx.Commit() != nil {
			return
		}
	}
}
func (e *engine) verify(c command) error {
	key, err := base64.StdEncoding.DecodeString(c.Body)
	if err != nil {
		return err
	}
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec("UPDATE signalmeow_identity_keys SET trust_level='TRUSTED_VERIFIED' WHERE account_id=? AND their_service_id=? AND key=?", e.client.Store.ACI.String(), c.Chat, key)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		return errors.New("identity changed")
	}
	if _, err = tx.Exec("UPDATE chats SET changed=0 WHERE chat=?", c.Chat); err != nil {
		return err
	}
	if err = tx.Commit(); err == nil {
		emit("verified", nil)
	}
	return err
}
func actionPayload(tx *sql.Tx, c command) ([]byte, error) {
	if c.Target == 0 {
		return nil, nil
	}
	var author, body string
	var ts uint64
	if err := tx.QueryRow("SELECT sender,body,ts FROM messages WHERE id=? AND chat=?", c.Target, c.Chat).Scan(&author, &body, &ts); err != nil {
		return nil, err
	}
	peer, err := ls.ServiceIDFromString(author)
	if err != nil {
		return nil, err
	}
	msg := new(pb.DataMessage)
	if c.Kind == "react" {
		msg.Reaction = &pb.DataMessage_Reaction{Emoji: &c.Body, TargetAuthorAciBinary: peer.UUID[:], TargetAuthorAci: &author, TargetSentTimestamp: &ts}
	} else {
		msg.Quote = &pb.DataMessage_Quote{Text: &body, AuthorAciBinary: peer.UUID[:], AuthorAci: &author, Id: &ts}
	}
	return proto.Marshal(msg)
}

func (e *engine) editGroup(c command) error {
	if !e.connected.Load() {
		return errors.New("offline")
	}
	gid := types.GroupIdentifier(c.Chat)
	if _, err := gid.Bytes(); err != nil {
		return err
	}
	cctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	g, _, err := e.client.RetrieveGroupByID(cctx, gid, 0)
	if err != nil {
		return err
	}
	admin := false
	for _, m := range g.Members {
		if m.ACI == e.client.Store.ACI && m.Role == sm.GroupMember_ADMINISTRATOR {
			admin = true
		}
	}
	if !admin || g.Terminated {
		return errors.New("admin required")
	}
	change := new(sm.GroupChange)
	switch c.Kind {
	case "rename":
		if len(c.Body) == 0 || len(c.Body) > 128 {
			return errors.New("invalid title")
		}
		change.ModifyTitle = &c.Body
	case "invite", "remove":
		peer, err := ls.ServiceIDFromString(c.Body)
		if err != nil || peer.Type != ls.ServiceIDTypeACI || peer.UUID == e.client.Store.ACI {
			return errors.New("invalid contact")
		}
		if c.Kind == "invite" {
			change.AddMembers = []*sm.AddMember{{GroupMember: sm.GroupMember{ACI: peer.UUID, Role: sm.GroupMember_DEFAULT}}}
		} else {
			change.DeleteMembers = []*uuid.UUID{&peer.UUID}
		}
	default:
		return errors.New("unknown group edit")
	}
	revision, err := e.client.UpdateGroup(cctx, change, gid)
	if err != nil {
		return err
	}
	return e.queueGroup(c.Chat, revision)
}
