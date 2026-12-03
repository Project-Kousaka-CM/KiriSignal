package sis.kousaka.kirisignal;

import static android.R.attr.textAppearanceLarge;
import static android.R.attr.textAppearanceMedium;
import static android.R.attr.textAppearanceSmall;

import android.app.*;
import android.content.*;
import android.graphics.*;
import android.os.*;
import android.text.InputFilter;
import android.util.TypedValue;
import android.view.*;
import android.widget.*;
import com.google.zxing.BarcodeFormat;
import com.google.zxing.common.BitMatrix;
import com.google.zxing.qrcode.QRCodeWriter;
import java.io.*;
import java.text.DateFormat;
import java.util.Date;
import org.json.*;

public final class MainActivity extends Activity implements LinkService.Observer {
  String screen = "home", chat = "", title = "", attachment = "", mime = "", draft = "";
  long before, beforeId, reply;
  int listOffset;
  android.util.LruCache<String, Bitmap> avatars = new android.util.LruCache<String, Bitmap>(64);
  LinearLayout root;
  TextView banner, empty;
  EditText composer;
  Button send;
  ListView list;
  Rows adapter;
  boolean sending;
  ChatPhotos photos;

  int dp(float n) {
    return Math.round(n * getResources().getDisplayMetrics().density);
  }

  TextView label(String s, int appearance) {
    return label(this, s, appearance);
  }

  TextView label(Context context, String s, int appearance) {
    TextView t = new TextView(context);
    TypedValue style = new TypedValue();
    if (context.getTheme().resolveAttribute(appearance, style, true) && style.resourceId != 0)
      t.setTextAppearance(context, style.resourceId);
    t.setText(s);
    return t;
  }

  Button button(String s, View.OnClickListener l) {
    Button b = new Button(this);
    b.setText(s);
    b.setOnClickListener(l);
    return b;
  }

  public void onCreate(Bundle b) {
    super.onCreate(b);
    photos = new ChatPhotos(this);
    getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
    if (b != null) {
      screen = b.getString("screen", "home");
      chat = b.getString("chat", "");
      title = b.getString("title", "");
      draft = b.getString("draft", "");
      attachment = b.getString("file", "");
      mime = b.getString("mime", "");
      before = b.getLong("before");
      beforeId = b.getLong("beforeId");
      reply = b.getLong("reply");
      listOffset = b.getInt("listOffset");
    }
    LinkService.action(this, "open");
  }

  protected void onSaveInstanceState(Bundle b) {
    super.onSaveInstanceState(b);
    b.putString("screen", screen);
    b.putString("chat", chat);
    b.putString("title", title);
    b.putString("draft", composer == null ? draft : composer.getText().toString());
    b.putString("file", attachment);
    b.putString("mime", mime);
    b.putLong("before", before);
    b.putLong("beforeId", beforeId);
    b.putLong("reply", reply);
    b.putInt("listOffset", listOffset);
  }

  protected void onResume() {
    super.onResume();
    LinkService.observer = this;
    ((NotificationManager) getSystemService(NOTIFICATION_SERVICE)).cancel(2);
    draw();
  }

  protected void onPause() {
    if (composer != null) draft = composer.getText().toString();
    LinkService.observer = null;
    photos.clear();
    super.onPause();
  }

  protected void onDestroy() {
    photos.destroy();
    super.onDestroy();
  }

  void draw() {
    photos.cancel();
    composer = null;
    list = null;
    adapter = null;
    send = null;
    root = new LinearLayout(this);
    root.setOrientation(LinearLayout.VERTICAL);
    setContentView(root);
    boolean linked = LinkService.linked(this);
    if (!linked) screen = "home";
    boolean home = screen.equals("home"), thread = screen.equals("thread");
    String screenTitle = home ? "KiriSignal" : thread ? title : "Contacts";
    ActionBar bar = getActionBar();
    if (bar == null) setTitle(screenTitle);
    else {
      bar.setDisplayHomeAsUpEnabled(!home);
      bar.setTitle(screenTitle);
    }
    banner = new TextView(this, null, android.R.attr.listSeparatorTextViewStyle);
    banner.setSingleLine(false);
    banner.setText(LinkService.bannerText());
    root.addView(banner);
    if (!linked) {
      onboarding();
      invalidateOptionsMenu();
      return;
    }
    if (thread && before > 0)
      root.addView(
          button(
              "Latest messages",
              v -> {
                before = 0;
                draw();
              }));
    list = new ListView(this);
    list.setStackFromBottom(thread);
    adapter = new Rows();
    list.setAdapter(adapter);
    list.setOnItemClickListener(
        (p, v, i, id) -> {
          JSONObject row = adapter.rows.optJSONObject(i);
          if (row == null) return;
          if (thread) messageAction(row);
          else {
            chat = row.optString("chat");
            title = row.optString("title");
            before = 0;
            screen = "thread";
            draft = "";
            reply = 0;
            draw();
          }
        });
    if (thread) {
      list.setOnScrollListener(
          new AbsListView.OnScrollListener() {
            public void onScrollStateChanged(AbsListView v, int state) {
              if (state == SCROLL_STATE_IDLE) {
                seen();
                photos.schedule();
              }
            }

            public void onScroll(AbsListView v, int first, int count, int total) {
              photos.schedule();
            }
          });
      list.setOnItemLongClickListener(
          (p, v, i, id) -> {
            JSONObject row = adapter.rows.optJSONObject(i);
            if (row == null) return false;
            new AlertDialog.Builder(this)
                .setItems(
                    canRetry(row)
                        ? new String[] {"Reply", "React", "Retry"}
                        : new String[] {"Reply", "React"},
                    (d, which) -> {
                      if (which == 2) retryMessage(row.optLong("id"));
                      else if (which == 0) {
                        reply = row.optLong("id");
                        composer.setHint("Reply to message");
                        composer.requestFocus();
                      } else {
                        String[] emoji = {"👍", "❤️", "😂", "😮", "😢", "🙏"};
                        new AlertDialog.Builder(this)
                            .setTitle("React")
                            .setItems(
                                emoji,
                                (a, n) -> {
                                  JSONObject j = cmd("queue");
                                  put(j, "body", emoji[n]);
                                  put(j, "target", row.optLong("id"));
                                  put(j, "kind", "react");
                                  LinkService.send(j);
                                })
                            .show();
                      }
                    })
                .show();
            return true;
          });
    }
    root.addView(list, new LinearLayout.LayoutParams(-1, 0, 1));
    empty =
        label(
            thread ? "No cached messages" : home ? "No conversations yet" : "No synced contacts",
            textAppearanceMedium);
    empty.setGravity(Gravity.CENTER);
    root.addView(empty);
    list.setEmptyView(empty);
    if (thread) {
      LinearLayout strip = new LinearLayout(this);
      strip.setGravity(Gravity.BOTTOM);
      root.addView(strip);
      composer = new EditText(this);
      composer.setHint(attachment.isEmpty() ? "Message" : "Add a caption");
      composer.setMaxLines(4);
      composer.setText(draft);
      composer.setFilters(new InputFilter[] {new InputFilter.LengthFilter(3000)});
      strip.addView(composer, new LinearLayout.LayoutParams(0, -2, 1));
      send =
          button(
              "Send",
              v -> {
                if (sending) return;
                String text = composer.getText().toString();
                if (text.trim().isEmpty() && attachment.isEmpty()) return;
                if (LinkService.active == null || LinkService.active.process == null) {
                  toast("Waiting for local service");
                  return;
                }
                sending = true;
                send.setEnabled(false);
                JSONObject j = cmd("queue");
                put(j, "body", text);
                put(j, "file", attachment);
                put(j, "mime", mime);
                put(j, "target", reply);
                LinkService.send(j);
              });
      strip.addView(send);
    }
    refresh();
    invalidateOptionsMenu();
  }

  void onboarding() {
    ScrollView scroll = new ScrollView(this);
    root.addView(scroll);
    LinearLayout panel = new LinearLayout(this);
    panel.setOrientation(LinearLayout.VERTICAL);
    panel.setGravity(Gravity.CENTER_HORIZONTAL);
    panel.setPadding(dp(20), dp(20), dp(20), dp(16));
    scroll.addView(panel);
    TextView heading = label("Link this device", textAppearanceLarge);
    panel.addView(heading);
    TextView instructions =
        label(
            "On your primary phone, open Signal settings → Linked devices and scan the code.",
            textAppearanceMedium);
    instructions.setPadding(0, dp(12), 0, dp(16));
    panel.addView(instructions);
    if (!LinkService.qr.isEmpty()) {
      try {
        int width = Math.min(getResources().getDisplayMetrics().widthPixels - dp(40), dp(280));
        BitMatrix matrix =
            new QRCodeWriter().encode(LinkService.qr, BarcodeFormat.QR_CODE, width, width);
        int[] pixels = new int[width * width];
        for (int y = 0; y < width; y++)
          for (int x = 0; x < width; x++)
            pixels[y * width + x] = matrix.get(x, y) ? 0xff000000 : 0xffffffff;
        ImageView view = new ImageView(this);
        view.setContentDescription("Signal device link code");
        view.setImageBitmap(Bitmap.createBitmap(pixels, width, width, Bitmap.Config.ARGB_8888));
        panel.addView(view, width, width);
      } catch (Exception ignored) {
        panel.addView(label("Code unavailable", textAppearanceMedium));
      }
    }
    boolean pairing = LinkService.pairing;
    panel.addView(
        button(
            pairing ? "Cancel" : "Create link code",
            v -> LinkService.action(this, pairing ? "cancel" : "link")));
  }

  void seen() {
    if (LinkService.observer != this || list == null || adapter == null || !screen.equals("thread"))
      return;
    JSONArray ids = new JSONArray();
    for (int i = Math.max(0, list.getFirstVisiblePosition());
        i <= list.getLastVisiblePosition();
        i++) {
      JSONObject r = adapter.rows.optJSONObject(i);
      if (r != null && r.optInt("ours") == 0) ids.put(r.optLong("id"));
    }
    if (ids.length() > 0) {
      JSONObject j = cmd("seen");
      put(j, "ids", ids);
      LinkService.send(j);
    }
  }

  void messageAction(JSONObject row) {
    long id = row.optLong("id");
    if (ChatPhotos.isPhoto(row)) {
      photos.tap(row);
    } else if (row.optInt("downloadable") == 1) {
      JSONObject j = cmd("media");
      put(j, "id", id);
      LinkService.send(j);
    } else if (canRetry(row)) retryMessage(id);
  }

  boolean canRetry(JSONObject row) {
    String state = row.optString("state");
    return state.equals("Check delivery") || state.equals("Failed");
  }

  void retryMessage(long id) {
    new AlertDialog.Builder(this)
        .setTitle("Retry message?")
        .setMessage(
            "The previous attempt may have reached the recipient. Check the conversation on your"
                + " primary phone first.")
        .setNegativeButton("Cancel", null)
        .setPositiveButton(
            "Retry",
            (d, w) -> {
              JSONObject j = cmd("retry");
              put(j, "id", id);
              LinkService.send(j);
            })
        .show();
  }

  void toast(String s) {
    Toast.makeText(this, s, Toast.LENGTH_SHORT).show();
  }

  JSONObject cmd(String op) {
    JSONObject j = new JSONObject();
    put(j, "op", op);
    put(j, "chat", chat);
    return j;
  }

  static void put(JSONObject j, String key, Object val) {
    try {
      j.put(key, val);
    } catch (JSONException ignored) {
    }
  }

  final Handler handler = new Handler();
  final Runnable refreshTask = () -> refresh();

  void refresh() {
    if (!LinkService.linked(this)) return;
    JSONObject j =
        cmd(screen.equals("home") ? "list" : screen.equals("thread") ? "history" : "contacts");
    put(j, "before", screen.equals("thread") ? before : listOffset);
    put(j, "id", beforeId);
    LinkService.send(j);
  }

  public void event(JSONObject j) {
    String e = j.optString("event");
    banner.setText(LinkService.bannerText());
    if (e.equals("status") && LinkService.status.equals("Service interrupted")) {
      sending = false;
      if (send != null) send.setEnabled(true);
    }
    if (e.equals("reset")) {
      avatars.evictAll();
      photos.clear();
      draft = "";
      attachment = "";
      sending = false;
      reply = 0;
    }
    if (e.equals("linked")
        || e.equals("reset")
        || e.equals("qr")
        || e.equals("unlinked")
        || (e.equals("status") && !LinkService.linked(this))) {
      draw();
      return;
    }
    if (e.equals("status") && LinkService.status.equals("Connected")) photos.retryVisible();
    if (e.equals("identity")) {
      toast("A contact’s safety number changed");
    }
    if (e.equals("error")) {
      sending = false;
      if (send != null) send.setEnabled(true);
      toast(j.optString("text"));
      return;
    }
    if (e.equals("queued") && sending) {
      reply = 0;
      sending = false;
      if (send != null) send.setEnabled(true);
      if (j.optString("chat").equals(chat)) {
        attachment = "";
        draft = "";
        if (composer != null) {
          composer.setText("");
          composer.setHint("Message");
        }
      }
    }
    if (e.equals("changed") || e.equals("queued") || e.equals("status")) {
      handler.removeCallbacks(refreshTask);
      handler.postDelayed(refreshTask, 100);
      return;
    }
    if (e.equals("verified")) {
      toast("Safety number verified");
      return;
    }
    if ((e.equals("members") || e.equals("candidates")) && chat.equals(j.optString("chat"))) {
      JSONArray rows = j.optJSONArray("rows");
      String[] names = new String[rows.length()];
      for (int i = 0; i < names.length; i++) {
        JSONObject r = rows.optJSONObject(i);
        names[i] = r.optString("title") + (r.optInt("role") == 2 ? " · Admin" : "");
      }
      new AlertDialog.Builder(this)
          .setTitle(e.equals("members") ? "Group members" : "Invite contact")
          .setItems(
              names,
              (d, i) -> {
                String op = e.equals("members") ? "remove" : "invite";
                JSONObject row = rows.optJSONObject(i);
                new AlertDialog.Builder(this)
                    .setTitle(op.equals("remove") ? "Remove member?" : "Invite contact?")
                    .setMessage(row.optString("title"))
                    .setNegativeButton("Cancel", null)
                    .setPositiveButton("Confirm", (a, w) -> groupEdit(op, row.optString("peer")))
                    .show();
              })
          .setPositiveButton("Close", null)
          .show();
      return;
    }
    if (e.equals("safety") && chat.equals(j.optString("chat"))) {
      new AlertDialog.Builder(this)
          .setTitle("Compare safety numbers")
          .setMessage(j.optString("text").replaceAll("(.{5})(?!$)", "$1 "))
          .setNegativeButton("Close", null)
          .setPositiveButton(
              "Numbers match",
              (d, w) -> {
                JSONObject v = cmd("verify");
                put(v, "body", j.optString("key"));
                LinkService.send(v);
              })
          .show();
      return;
    }
    if ((e.equals("media") || e.equals("mediaError")) && chat.equals(j.optString("chat"))) {
      if (photos.mediaEvent(j)) return;
      if (e.equals("mediaError")) toast("Attachment unavailable");
      else if (!j.optString("mime").startsWith("image/")) showMedia(j);
      return;
    }
    if (adapter != null
        && ((screen.equals("thread") && e.equals("history") && chat.equals(j.optString("chat")))
            || (screen.equals("home") && e.equals("list"))
            || (screen.equals("contacts") && e.equals("contacts")))) {
      adapter.rows = j.optJSONArray("rows");
      adapter.notifyDataSetChanged();
      if (!screen.equals("thread")) invalidateOptionsMenu();
      if (e.equals("history") && before == 0) list.setSelection(adapter.getCount() - 1);
      if (e.equals("history")) {
        list.post(() -> seen());
        photos.schedule();
      }
    }
  }

  void showMedia(JSONObject j) {
    String type = j.optString("mime");
    String file = new File(LinkService.data(this), j.optString("file")).getPath();
    if (type.startsWith("audio/") || type.startsWith("video/")) {
      AlertDialog.Builder builder = new AlertDialog.Builder(this);
      VideoView player = new VideoView(builder.getContext());
      MediaController controls = new MediaController(builder.getContext());
      player.setMediaController(controls);
      player.setVideoPath(file);
      player.setOnErrorListener(
          (p, w, x) -> {
            toast("Codec unavailable on this handset");
            return true;
          });
      AlertDialog dialog =
          builder.setTitle("Attachment").setView(player).setPositiveButton("Close", null).create();
      dialog.setOnDismissListener(d -> player.stopPlayback());
      dialog.show();
      player.start();
      return;
    }
    toast("Attachment cached. Preview unavailable for this format.");
  }

  class Rows extends BaseAdapter {
    JSONArray rows = new JSONArray();

    public int getCount() {
      return rows.length();
    }

    public Object getItem(int i) {
      return rows.opt(i);
    }

    public long getItemId(int i) {
      return i;
    }

    public View getView(int i, View recycled, ViewGroup parent) {
      JSONObject row = rows.optJSONObject(i);
      boolean thread = screen.equals("thread"), ours = row.optInt("ours") != 0;
      LinearLayout frame = new LinearLayout(MainActivity.this);
      frame.setPadding(dp(8), dp(4), dp(8), dp(4));
      frame.setGravity(thread && ours ? Gravity.RIGHT : Gravity.LEFT);
      if (!thread && row.optString("chat").matches("[a-fA-F0-9-]{36}")) {
        File file =
            new File(LinkService.data(MainActivity.this), "avatar-" + row.optString("chat"));
        if (file.isFile()) {
          String key = file.getName() + file.lastModified();
          Bitmap pic = avatars.get(key);
          if (pic == null) {
            BitmapFactory.Options o = new BitmapFactory.Options();
            o.inJustDecodeBounds = true;
            BitmapFactory.decodeFile(file.getPath(), o);
            o.inSampleSize = 1;
            while (Math.max(o.outWidth, o.outHeight) / o.inSampleSize > 64) o.inSampleSize *= 2;
            o.inJustDecodeBounds = false;
            pic = BitmapFactory.decodeFile(file.getPath(), o);
            if (pic != null) avatars.put(key, pic);
          }
          if (pic != null) {
            ImageView icon = new ImageView(MainActivity.this);
            icon.setImageBitmap(pic);
            frame.addView(icon, dp(44), dp(44));
          }
        }
      }
      LinearLayout bubble = new LinearLayout(MainActivity.this);
      bubble.setOrientation(LinearLayout.VERTICAL);
      bubble.setPadding(dp(10), dp(7), dp(10), dp(7));
      frame.addView(bubble);
      TextView text =
          label(
              thread
                  ? (row.optString("body").isEmpty() ? "Attachment" : row.optString("body"))
                  : row.optString("title"),
              textAppearanceMedium);
      if (thread && !ours && chat.length() == 44)
        bubble.addView(
            label(row.optString("author", row.optString("sender")), textAppearanceSmall));
      boolean photo = thread && ChatPhotos.isPhoto(row);
      if (photo) photos.bind(bubble, row);
      if (!photo
          || !(row.optString("body").isEmpty() || "Attachment".equals(row.optString("body"))))
        bubble.addView(text);
      if (thread && !row.isNull("emoji"))
        bubble.addView(label(row.optString("emoji"), textAppearanceSmall));
      String sub =
          thread
              ? DateFormat.getDateTimeInstance(DateFormat.SHORT, DateFormat.SHORT)
                      .format(new Date(row.optLong("ts")))
                  + " · "
                  + row.optString("state")
              : row.isNull("last") ? "" : row.optString("last");
      if (row.optInt("changed") != 0) sub = "Safety number changed · compare before sending";
      if (!sub.isEmpty()) {
        TextView small = label(sub, textAppearanceSmall);
        small.setMaxLines(2);
        bubble.addView(small);
      }
      return frame;
    }
  }

  public boolean onCreateOptionsMenu(Menu m) {
    if (LinkService.linked(this)) {
      if (!screen.equals("thread")) {
        if (listOffset > 0) m.add("Previous page");
        if (adapter != null && adapter.getCount() == 50) m.add("Next page");
      }
      if (screen.equals("home"))
        m.add("New message").setShowAsAction(MenuItem.SHOW_AS_ACTION_IF_ROOM);
      if (screen.equals("thread")) {
        m.add("Attachment");
        if (chat.length() == 44) {
          m.add("Group members");
          m.add("Invite contact");
          m.add("Rename group");
        } else m.add("Safety number");
        m.add("Older messages");
      }
      if (screen.equals("contacts")) m.add("Sync contacts");
    }
    m.add("Settings");
    return true;
  }

  public boolean onOptionsItemSelected(MenuItem item) {
    if (item.getItemId() == android.R.id.home) {
      onBackPressed();
      return true;
    }
    String choice = item.getTitle().toString();
    if (choice.equals("Next page") || choice.equals("Previous page")) {
      listOffset = Math.max(0, listOffset + (choice.equals("Next page") ? 50 : -50));
      draw();
    }
    if (choice.equals("New message")) {
      listOffset = 0;
      screen = "contacts";
      draw();
    }
    if (choice.equals("Older messages") && adapter.getCount() > 0) {
      before = adapter.rows.optJSONObject(0).optLong("ts");
      beforeId = adapter.rows.optJSONObject(0).optLong("id");
      draft = composer.getText().toString();
      draw();
    }
    if (choice.equals("Rename group")) {
      AlertDialog.Builder builder = new AlertDialog.Builder(this);
      EditText field = new EditText(builder.getContext());
      field.setText(title);
      field.setSingleLine(true);
      field.setSelectAllOnFocus(true);
      builder
          .setTitle("Rename group")
          .setView(field)
          .setNegativeButton("Cancel", null)
          .setPositiveButton(
              "Rename", (d, w) -> groupEdit("rename", field.getText().toString().trim()))
          .show();
    }
    if (choice.equals("Invite contact")) LinkService.send(cmd("candidates"));
    if (choice.equals("Group members")) LinkService.send(cmd("members"));
    if (choice.equals("Sync contacts")) LinkService.send(cmd("sync"));
    if (choice.equals("Safety number")) LinkService.send(cmd("safety"));
    if (choice.equals("Attachment")) {
      Intent i =
          new Intent(Intent.ACTION_GET_CONTENT)
              .setType("*/*")
              .addCategory(Intent.CATEGORY_OPENABLE);
      try {
        startActivityForResult(i, 1);
      } catch (ActivityNotFoundException ex) {
        toast("No file picker installed");
      }
    }
    if (choice.equals("Settings")) settings();
    return true;
  }

  void groupEdit(String kind, String value) {
    JSONObject j = cmd("editGroup");
    put(j, "kind", kind);
    put(j, "body", value);
    LinkService.send(j);
  }

  AlertDialog settings() {
    android.content.SharedPreferences prefs = getSharedPreferences("settings", 0);
    AlertDialog.Builder b = new AlertDialog.Builder(this);
    Context theme = b.getContext();
    LinearLayout panel = new LinearLayout(theme);
    panel.setPadding(dp(16), dp(8), dp(16), dp(4));
    panel.setOrientation(LinearLayout.VERTICAL);
    CheckBox enabled = new CheckBox(theme);
    enabled.setText(R.string.message_notifications);
    enabled.setChecked(prefs.getBoolean("notify", true));
    panel.addView(enabled);
    panel.addView(label(theme, getString(R.string.notification_previews), textAppearanceMedium));
    RadioGroup modes = new RadioGroup(theme);
    String[] labels = getResources().getStringArray(R.array.notification_preview_modes);
    int selected = LinkService.previewMode(this);
    for (int i = 0; i < labels.length; i++) {
      RadioButton option = new RadioButton(theme);
      option.setId(i + 1);
      option.setText(labels[i]);
      option.setEnabled(enabled.isChecked());
      modes.addView(option);
    }
    modes.check(selected + 1);
    NotificationManager manager = (NotificationManager) getSystemService(NOTIFICATION_SERVICE);
    modes.setOnCheckedChangeListener(
        (group, id) -> {
          prefs.edit().putInt("previewMode", id - 1).apply();
          manager.cancel(2);
        });
    enabled.setOnCheckedChangeListener(
        (box, on) -> {
          prefs.edit().putBoolean("notify", on).apply();
          for (int i = 0; i < modes.getChildCount(); i++) modes.getChildAt(i).setEnabled(on);
          if (!on) manager.cancel(2);
        });
    panel.addView(modes);
    ScrollView scroll = new ScrollView(theme);
    scroll.addView(panel);
    b.setTitle("KiriSignal settings").setView(scroll).setPositiveButton("Done", null);
    return b.setNeutralButton(
            "Clear local data",
            (d, w) ->
                new AlertDialog.Builder(this)
                    .setTitle("Remove KiriSignal data?")
                    .setMessage(
                        "This removes credentials, messages and cached media on this handset."
                            + " Remove KiriSignal from Linked devices on your primary phone as"
                            + " well.")
                    .setNegativeButton("Cancel", null)
                    .setPositiveButton(
                        "Remove",
                        (a, v) -> {
                          draft = "";
                          attachment = "";
                          chat = "";
                          LinkService.action(this, "erase");
                        })
                    .show())
        .show();
  }

  protected void onActivityResult(int code, int result, Intent data) {
    super.onActivityResult(code, result, data);
    if (code != 1 || result != RESULT_OK || data == null || data.getData() == null) return;
    final android.net.Uri uri = data.getData();
    if (!"content".equals(uri.getScheme()) && !"file".equals(uri.getScheme())) return;
    final String destination = chat;
    new Thread(
            () -> {
              File file = null;
              try {
                if ("file".equals(uri.getScheme())) {
                  File chosen = new File(uri.getPath()).getCanonicalFile();
                  File external = Environment.getExternalStorageDirectory().getCanonicalFile();
                  if (!chosen.getPath().startsWith(external.getPath() + File.separator))
                    throw new IOException();
                }
                file = File.createTempFile("out-", ".bin", LinkService.data(this));
                InputStream in = getContentResolver().openInputStream(uri);
                try {
                  OutputStream out = new FileOutputStream(file);
                  try {
                    byte[] b = new byte[8192];
                    int n, total = 0;
                    while ((n = in.read(b)) != -1) {
                      total += n;
                      if (total > 4 * 1024 * 1024) throw new IOException();
                      out.write(b, 0, n);
                    }
                  } finally {
                    out.close();
                  }
                } finally {
                  in.close();
                }
                final File selected = file;
                final String type = getContentResolver().getType(uri);
                runOnUiThread(
                    () -> {
                      if (isFinishing() || !chat.equals(destination) || !LinkService.linked(this)) {
                        selected.delete();
                        return;
                      }
                      discardAttachment();
                      attachment = selected.getName();
                      mime = type == null ? "application/octet-stream" : type;
                      if (composer != null) composer.setHint("Add a caption");
                      toast("Attachment selected");
                    });
              } catch (Exception ex) {
                if (file != null) file.delete();
                runOnUiThread(() -> toast("Could not import attachment (4 MiB limit)"));
              }
            })
        .start();
  }

  void discardAttachment() {
    if (!attachment.isEmpty()) {
      new File(LinkService.data(this), attachment).delete();
      attachment = "";
    }
  }

  public void onBackPressed() {
    if (!screen.equals("home")) {
      if (sending) {
        toast("Saving message to queue");
        return;
      }
      discardAttachment();
      listOffset = 0;
      chat = "";
      draft = "";
      reply = 0;
      before = 0;
      screen = "home";
      draw();
    } else super.onBackPressed();
  }
}
