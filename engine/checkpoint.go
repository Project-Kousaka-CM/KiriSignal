// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	ls "go.mau.fi/mautrix-signal/pkg/libsignalgo"
	sm "go.mau.fi/mautrix-signal/pkg/signalmeow"
	"go.mau.fi/util/dbutil"
)

// Store the manifest cursor in the transaction that applies its records.
func (e *engine) checkpoint(db *dbutil.Database) error {
	key := sha256.Sum256(e.client.Store.MasterKey)
	var version uint64
	var records []string
	var data []byte
	err := e.db.QueryRow("SELECT version,records FROM manifest WHERE id=1 AND key_hash=?", key[:]).Scan(&version, &data)
	if err == nil {
		if err = json.Unmarshal(data, &records); err != nil {
			return err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	e.client.RestoreStorageCursor(version, records)
	e.client.SaveStorageCursor = func(c context.Context, key []byte, update *sm.StorageUpdate) error {
		for _, record := range update.NewRecords {
			chat := ""
			var blocked bool
			var muted uint64
			if v := record.StorageRecord.GetGroupV2(); v != nil && len(v.MasterKey) == 32 {
				gid, err := ls.GroupMasterKey(v.MasterKey).GroupIdentifier()
				if err != nil {
					return err
				}
				chat = gid.String()
				blocked = v.Blocked
				muted = v.MutedUntilTimestamp
			}
			if v := record.StorageRecord.GetContact(); v != nil {
				id, err := sm.ParseStringOrBinaryUUID(v.Aci, v.AciBinary)
				if err == nil {
					chat = id.String()
					blocked = v.Blocked
					muted = v.MutedUntilTimestamp
				}
			}
			if chat != "" {
				if _, err := db.Exec(c, "INSERT OR REPLACE INTO policy(chat,blocked,mute) VALUES(?,?,?)", chat, blocked, min(muted, uint64(1<<63-1))); err != nil {
					return err
				}
			}
		}
		digest := sha256.Sum256(key)
		encoded, err := json.Marshal(update.KnownRecords)
		if err != nil {
			return err
		}
		if _, err = db.Exec(c, "INSERT OR REPLACE INTO manifest(id,key_hash,version,records) VALUES(1,?,?,?)", digest[:], update.Version, encoded); err != nil {
			return err
		}
		_, err = db.Exec(c, "INSERT OR IGNORE INTO group_meta(chat,want) SELECT group_identifier,0 FROM signalmeow_groups")
		return err
	}
	e.client.StorageUpdated = func() {
		select {
		case e.groups <- struct{}{}:
		default:
		}
		e.kick()
		emit("changed", nil)
	}
	return nil
}
