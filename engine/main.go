// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/rs/zerolog"
	sm "go.mau.fi/mautrix-signal/pkg/signalmeow"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/store"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/web"
	"go.mau.fi/util/dbutil"
)

type object map[string]any

var pipe sync.Mutex

func emit(kind string, fields object) {
	if fields == nil {
		fields = object{}
	}
	fields["event"] = kind
	pipe.Lock()
	defer pipe.Unlock()
	if json.NewEncoder(os.Stdout).Encode(fields) != nil {
		os.Exit(0)
	}
}
func status(s string) { emit("status", object{"text": s}) }

type engine struct {
	connected    atomic.Bool
	transferOnce sync.Once
	network      connectivity
	jobs         *jobs
	reconnect    chan struct{}
	groups       chan struct{}

	db     *sql.DB
	client *sm.Client
	wake   chan struct{}
}
type command struct {
	Op, Chat, Body, File, Mime string
	Before, ID, Target         int64
	IDs                        []int64
	Kind                       string
}

var ctx = context.Background()

// Legacy Android exposes the active DNS server through system properties.
func resolver() {
	if _, err := os.Stat("/system/bin/getprop"); err != nil {
		return
	}
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(c context.Context, network, ignored string) (net.Conn, error) {
		raw, err := exec.CommandContext(c, "/system/bin/getprop", "net.dns1").Output()
		addr := strings.TrimSpace(string(raw))
		if err != nil || net.ParseIP(addr) == nil {
			return nil, errors.New("DNS unavailable")
		}
		return (&net.Dialer{}).DialContext(c, network, net.JoinHostPort(addr, "53"))
	}}
}

func main() {
	syscall.Umask(0077)
	syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{})
	syscall.RawSyscall6(syscall.SYS_PRCTL, syscall.PR_SET_DUMPABLE, 0, 0, 0, 0, 0)
	if dir, err := os.Getwd(); err == nil {
		os.Setenv("TMPDIR", dir)
	}
	leftovers, _ := filepath.Glob("signalmeow-transfer-archive-*")
	for _, name := range leftovers {
		os.Remove(name)
	}
	debug.SetMemoryLimit(48 << 20)
	zerolog.SetGlobalLevel(zerolog.Disabled)
	resolver()
	if err := run(); err != nil {
		status("Local protocol service failed")
		os.Exit(1)
	}
}
func run() error {
	// Terminate when the hosting service dies, even while waiting for a QR scan.
	parent := os.Getppid()
	syscall.RawSyscall6(syscall.SYS_PRCTL, 1, uintptr(syscall.SIGKILL), 0, 0, 0, 0)
	if parent == 1 || os.Getppid() != parent {
		return nil
	}
	db, err := sql.Open("sqlite3", "file:signal.db?_foreign_keys=on&_busy_timeout=10000&_journal_mode=WAL&_secure_delete=on&_txlock=immediate")
	if err != nil {
		return err
	}
	defer db.Close()
	wrapped, err := dbutil.NewWithDB(db, "sqlite3")
	if err != nil {
		return err
	}
	cont := store.NewStore(wrapped, dbutil.NoopLogger)
	if err = cont.Upgrade(ctx); err != nil {
		return err
	}
	e := &engine{jobs: newJobs(), reconnect: make(chan struct{}, 1), db: db, groups: make(chan struct{}, 1), wake: make(chan struct{}, 1)}
	if err = e.schema(); err != nil {
		return err
	}
	ds, err := cont.GetAllDevices(ctx)
	if err != nil {
		return err
	}
	if len(ds) == 0 {
		if len(os.Args) < 2 || os.Args[1] != "link" {
			emit("unlinked", nil)
			return nil
		}
		status("Opening secure provisioning connection")
		err = wrapped.DoTxn(ctx, nil, func(tx context.Context) error {
			for p := range sm.PerformProvisioning(tx, cont, "KiriSignal", true) {
				switch p.State {
				case sm.StateProvisioningURLReceived:
					emit("qr", object{"url": p.ProvisioningURL})
				case sm.StateProvisioningDataReceived:
					return nil
				case sm.StateProvisioningError:
					return p.Err
				}
			}
			return errors.New("unfinished provisioning")
		})
		if err != nil {
			status("Link failed or expired. Start a new code.")
			return nil
		}
		ds, err = cont.GetAllDevices(ctx)
		if err != nil {
			return err
		}
	}
	if len(ds) != 1 || ds[0].DeviceID <= 1 || !ds[0].IsDeviceLoggedIn() {
		return errors.New("invalid secondary device")
	}
	e.network.set(os.Getenv("KS_NETWORK") != "offline")
	web.BeforeWebsocket = e.network.wait
	e.client = sm.NewClient(ds[0], zerolog.Nop(), e.handle)
	if err = e.checkpoint(wrapped); err != nil {
		return err
	}
	emit("linked", nil)
	go e.connect()
	go e.outbox()
	go e.work()
	go e.groupWorker()
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 4096), 65536)
	for scanner.Scan() {
		var c command
		if json.Unmarshal(scanner.Bytes(), &c) == nil {
			if err := e.command(c); err != nil {
				emit("error", object{"text": "Operation unavailable"})
			}
		}
	}
	return scanner.Err()
}
func (e *engine) connect() {
	for delay := time.Second; ; delay = min(2*delay, time.Minute) {
		status("Connecting")
		ch, err := e.client.StartReceiveLoops(ctx)
		if err == nil {
		connectedLoop:
			for {
				select {
				case <-e.reconnect:
					e.client.ForceReconnect()
				case s, ok := <-ch:
					if !ok {
						break connectedLoop
					}
					switch s.Event {
					case sm.SignalConnectionEventConnected:
						e.connected.Store(true)
						status("Connected")
						e.transferOnce.Do(func() { go e.transfer() })
						e.kick()
						select {
						case e.groups <- struct{}{}:
						default:
						}
						if e.client.Store.MasterKey != nil {
							e.client.QueueStorageSync(ctx)
						}
						var n int
						e.db.QueryRow("SELECT count(*) FROM meta WHERE k='contacts'").Scan(&n)
						if n == 0 {
							e.jobs.put(command{Op: "sync"})
						}
					case sm.SignalConnectionEventLoggedOut:
						emit("revoked", nil)
						os.Exit(0)
					default:
						e.connected.Store(false)
						status("Reconnecting")
					}
				}
			}
			e.connected.Store(false)
			e.client.StopReceiveLoops()
		}
		time.Sleep(delay)
	}
}
