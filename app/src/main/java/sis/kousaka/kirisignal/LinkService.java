package sis.kousaka.kirisignal;

import android.app.*;
import android.content.*;
import android.net.*;
import android.os.Handler;
import android.os.IBinder;
import java.io.*;
import java.util.concurrent.*;
import org.json.*;

/** Sole owner of the protocol process. IPC is private inherited stdin/stdout. */
public final class LinkService extends Service {
  interface Observer {
    void event(JSONObject message);
  }

  static Observer observer;
  static LinkService active;
  static String status = "Starting", qr = "";
  private static String historyStatus = "";

  static String bannerText() {
    return status.equals("Connected") && !historyStatus.isEmpty()
        ? status + " · " + historyStatus
        : status;
  }

  static boolean pairing;
  final Handler ui = new Handler();
  final ExecutorService writer = Executors.newSingleThreadExecutor();
  volatile Process process;
  volatile int generation;
  boolean waking;
  int failures;

  static boolean linked(Context c) {
    return c.getSharedPreferences("device", 0).getBoolean("linked", false);
  }

  static File data(Context c) {
    return c.getDir("signal", MODE_PRIVATE);
  }

  static void action(Context c, String op) {
    c.startService(new Intent(c, LinkService.class).setAction(op));
  }

  static final int FULL = 0, SENDER = 1, GENERIC = 2;

  static int previewMode(Context c) {
    int mode = c.getSharedPreferences("settings", 0).getInt("previewMode", FULL);
    return mode == FULL || mode == SENDER ? mode : GENERIC;
  }

  static Notification messageNotice(Context c, JSONObject event) {
    int mode = previewMode(c);
    String sender = event.optString("sender");
    String title = mode == GENERIC || sender.isEmpty() ? "KiriSignal" : sender;
    String text = mode == FULL ? event.optString("preview") : "";
    return notice(c, title, text.isEmpty() ? "New message" : text);
  }

  static Notification notice(Context c, String title, String body) {
    PendingIntent pending =
        PendingIntent.getActivity(
            c, 0, new Intent(c, MainActivity.class).addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP), 0);
    return new Notification.Builder(c)
        .setSmallIcon(android.R.drawable.stat_notify_chat)
        .setContentTitle(title)
        .setContentText(body)
        .setContentIntent(pending)
        .getNotification();
  }

  final BroadcastReceiver network =
      new BroadcastReceiver() {
        public void onReceive(Context c, Intent i) {
          boolean available = online();
          if (linked(c) && process != null && (lastNetwork == null || lastNetwork != available)) {
            JSONObject command = new JSONObject();
            MainActivity.put(command, "op", "network");
            MainActivity.put(command, "body", available ? "online" : "offline");
            send(command);
          }
          lastNetwork = available;
          if (linked(c) && process == null && !waking && available) start(false);
        }
      };

  Boolean lastNetwork;

  boolean online() {
    NetworkInfo info =
        ((ConnectivityManager) getSystemService(CONNECTIVITY_SERVICE)).getActiveNetworkInfo();
    return info != null && info.isConnected();
  }

  public void onCreate() {
    super.onCreate();
    active = this;
    registerReceiver(network, new IntentFilter(ConnectivityManager.CONNECTIVITY_ACTION));
  }

  public IBinder onBind(Intent intent) {
    return null;
  }

  public int onStartCommand(Intent i, int flags, int id) {
    String op = i == null ? "open" : i.getAction();
    if (getSharedPreferences("device", 0).getBoolean("erasePending", false)) {
      erase();
      return START_NOT_STICKY;
    }
    if ("erase".equals(op)) {
      erase();
      return START_NOT_STICKY;
    }
    if ("cancel".equals(op) && !linked(this)) {
      stopChild();
      setStatus("Link cancelled");
      stopSelf();
      return START_NOT_STICKY;
    }
    if ("link".equals(op) && !linked(this)) {
      start(true);
    } else if (!waking
        && process == null
        && (linked(this) || new File(data(this), "signal.db").exists())) start(false);
    else if (!linked(this) && !waking && process == null) {
      setStatus("Ready to link");
      stopSelf();
    }
    return linked(this) ? START_STICKY : START_NOT_STICKY;
  }

  void setStatus(String s) {
    status = s;
    deliver(newEvent("status", "text", s));
  }

  static JSONObject newEvent(String name, String key, String value) {
    JSONObject j = new JSONObject();
    try {
      j.put("event", name);
      j.put(key, value);
    } catch (JSONException ignored) {
    }
    return j;
  }

  static void deliver(JSONObject j) {
    if (observer != null) observer.event(j);
  }

  synchronized void stopChild() {
    generation++;
    historyStatus = "";
    waking = false;
    pairing = false;
    qr = "";
    Process p = process;
    process = null;
    if (p != null) {
      p.destroy();
      try {
        p.waitFor();
      } catch (InterruptedException ex) {
        Thread.currentThread().interrupt();
      }
    }
  }

  void erase() {
    stopChild();
    getSharedPreferences("device", 0)
        .edit()
        .putBoolean("erasePending", true)
        .putBoolean("linked", false)
        .commit();
    boolean clean = true;
    File[] files = data(this).listFiles();
    if (files != null) for (File f : files) if (!f.delete()) clean = false;
    ((NotificationManager) getSystemService(NOTIFICATION_SERVICE)).cancelAll();
    stopForeground(true);
    if (clean) getSharedPreferences("device", 0).edit().clear().commit();
    status = clean ? "Local data removed" : "Removal incomplete. Clear data in Android settings.";
    deliver(newEvent("reset", "text", status));
    stopSelf();
  }

  File binary() {
    return new File(getApplicationInfo().nativeLibraryDir, "libkirisignal.so");
  }

  void start(final boolean link) {
    stopChild();
    final int token = generation;
    pairing = link;
    if (link)
      ui.postDelayed(
          () -> {
            if (token == generation && pairing && !linked(this)) {
              stopChild();
              setStatus("Link expired. Start a new code.");
              stopSelf();
            }
          },
          125000);
    waking = true;
    if (linked(this)) startForeground(1, notice(this, "KiriSignal", "Linked device service"));
    setStatus(link ? "Preparing link" : "Opening local messages");
    new Thread(
            new Runnable() {
              public void run() {
                Process child = null;
                try {
                  ProcessBuilder builder =
                      new ProcessBuilder(binary().getAbsolutePath(), link ? "link" : "open");
                  builder.directory(data(LinkService.this));
                  builder.environment().put("GOMAXPROCS", "2");
                  builder.environment().put("KS_NETWORK", online() ? "online" : "offline");
                  synchronized (LinkService.this) {
                    if (token != generation) return;
                    child = builder.start();
                    process = child;
                  }
                  final Process owned = child;
                  // Drain diagnostics without exposing payloads through Android logs.
                  new Thread(
                          new Runnable() {
                            public void run() {
                              try {
                                byte[] b = new byte[4096];
                                InputStream in = owned.getErrorStream();
                                while (in.read(b) != -1) {}
                                in.close();
                              } catch (IOException ignored) {
                              }
                            }
                          })
                      .start();
                  BufferedReader r =
                      new BufferedReader(new InputStreamReader(child.getInputStream(), "UTF-8"));
                  String line;
                  while ((line = r.readLine()) != null) {
                    final JSONObject j = new JSONObject(line);
                    ui.post(
                        new Runnable() {
                          public void run() {
                            if (token == generation) received(j);
                          }
                        });
                  }
                  r.close();
                } catch (Exception ignored) {
                } finally {
                  if (child != null) {
                    child.destroy();
                    try {
                      child.waitFor();
                    } catch (InterruptedException ignored) {
                    }
                  }
                  ui.post(
                      new Runnable() {
                        public void run() {
                          if (token != generation) return;
                          process = null;
                          waking = false;
                          pairing = false;
                          qr = "";
                          if (linked(LinkService.this)) {
                            setStatus("Service interrupted");
                            ui.postDelayed(
                                new Runnable() {
                                  public void run() {
                                    if (token == generation && online()) start(false);
                                  }
                                },
                                Math.min(120000, 2000L << Math.min(failures++, 6)));
                          } else {
                            if (!status.contains("failed")
                                && !status.contains("expired")
                                && !status.equals("Ready to link"))
                              setStatus("Protocol service stopped");
                            else setStatus(status);
                            stopSelf();
                          }
                        }
                      });
                }
              }
            },
            "Signal transport")
        .start();
  }

  void received(JSONObject j) {
    String type = j.optString("event");
    if (type.equals("status")) {
      status = j.optString("text");
      if (status.equals("Connected")) failures = 0;
    } else if (type.equals("historyStatus")) {
      historyStatus = j.optString("text");
    } else if (type.equals("qr")) {
      qr = j.optString("url");
      status = "Scan with your primary phone";
    } else if (type.equals("linked")) {
      pairing = false;
      qr = "";
      getSharedPreferences("device", 0).edit().putBoolean("linked", true).commit();
      startForeground(1, notice(this, "KiriSignal", "Linked device service"));
      action(this, "keep");
    } else if (type.equals("unlinked")) {
      getSharedPreferences("device", 0).edit().remove("linked").commit();
      status = "Ready to link";
    } else if (type.equals("revoked")) {
      erase();
      return;
    } else if (type.equals("incoming")
        && observer == null
        && getSharedPreferences("settings", 0).getBoolean("notify", true))
      ((NotificationManager) getSystemService(NOTIFICATION_SERVICE))
          .notify(2, messageNotice(this, j));
    deliver(j);
  }

  static void send(final JSONObject j) {
    final LinkService svc = active;
    if (svc == null) return;
    final Process p = svc.process;
    if (p == null) return;
    svc.writer.execute(
        new Runnable() {
          public void run() {
            try {
              OutputStream out = p.getOutputStream();
              out.write((j.toString() + "\n").getBytes("UTF-8"));
              out.flush();
            } catch (IOException ignored) {
            }
          }
        });
  }

  public void onDestroy() {
    unregisterReceiver(network);
    stopChild();
    writer.shutdownNow();
    active = null;
    super.onDestroy();
  }
}
