package sis.kousaka.kirisignal;

import android.app.AlertDialog;
import android.app.Notification;
import android.content.SharedPreferences;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.Color;
import android.os.SystemClock;
import android.test.ActivityInstrumentationTestCase2;
import android.view.View;
import android.view.ViewGroup;
import android.widget.ImageView;
import android.widget.TextView;
import com.davemorrissey.labs.subscaleview.SubsamplingScaleImageView;
import java.io.File;
import java.io.FileOutputStream;
import java.io.InputStream;
import org.json.JSONArray;
import org.json.JSONObject;

public final class PhotoAndNotificationTest extends ActivityInstrumentationTestCase2<MainActivity> {
  public PhotoAndNotificationTest() {
    super(MainActivity.class);
  }

  private View find(View view, String value) {
    if (view == null) return null;
    if (value.contentEquals(
        view.getContentDescription() == null ? "" : view.getContentDescription())) return view;
    if (view instanceof TextView && value.contentEquals(((TextView) view).getText())) return view;
    if (view instanceof ViewGroup) {
      ViewGroup group = (ViewGroup) view;
      for (int i = 0; i < group.getChildCount(); i++) {
        View match = find(group.getChildAt(i), value);
        if (match != null) return match;
      }
    }
    return null;
  }

  public void testPhotoBeforeTapAndFullSizeOnTap() throws Throwable {
    checkImage(null, 1200, 600);
  }

  public void testLosslessSticker() throws Throwable {
    checkImage("sticker-lossless.webp", 512, 512);
  }

  public void testLossyStickerWithAlpha() throws Throwable {
    checkImage("sticker-lossy.webp", 512, 512);
  }

  public void testAnimatedPngStickerStill() throws Throwable {
    checkImage("sticker-animated.png", 512, 512);
  }

  private void checkImage(String asset, int width, int height) throws Throwable {
    MainActivity a = getActivity();
    assertFalse("Use an unlinked test installation", LinkService.linked(a));
    getInstrumentation().waitForIdleSync();
    // An unlinked cold launch briefly opens SQLite on the service thread. Let the
    // resulting "unlinked" callback finish before injecting the local presentation fixture.
    long readyDeadline = SystemClock.elapsedRealtime() + 5000;
    while (LinkService.active != null && SystemClock.elapsedRealtime() < readyDeadline)
      Thread.sleep(50);
    getInstrumentation().waitForIdleSync();
    File file = new File(LinkService.data(a), "media-7001");
    File thumbnail = new File(file.getPath() + ".thumb");
    thumbnail.delete();
    String caption = asset == null ? "Photo caption" : "Sticker 🌿";
    try (FileOutputStream stream = new FileOutputStream(file)) {
      if (asset == null) {
        Bitmap original = Bitmap.createBitmap(width, height, Bitmap.Config.RGB_565);
        original.eraseColor(Color.BLUE);
        assertTrue(original.compress(Bitmap.CompressFormat.JPEG, 80, stream));
        original.recycle();
      } else {
        try (InputStream in = getInstrumentation().getContext().getAssets().open(asset)) {
          byte[] buf = new byte[1024];
          int count;
          while ((count = in.read(buf)) != -1) stream.write(buf, 0, count);
        }
      }
    }
    JSONObject row =
        new JSONObject()
            .put("id", 7001)
            .put(
                "mime",
                asset == null ? "image/jpeg" : asset.endsWith(".png") ? "image/png" : "image/webp")
            .put("downloadable", 1)
            .put("state", "Received")
            .put("body", caption);
    JSONObject history =
        new JSONObject()
            .put("event", "history")
            .put("chat", "fixture")
            .put("rows", new JSONArray().put(row));
    try {
      runTestOnUiThread(
          () -> {
            SharedPreferences device = a.getSharedPreferences("device", 0);
            device.edit().putBoolean("linked", true).commit();
            try {
              a.screen = "thread";
              a.chat = "fixture";
              a.draw();
              a.event(history);
            } finally {
              device.edit().remove("linked").commit();
            }
          });
      long deadline = SystemClock.elapsedRealtime() + 10000;
      while (!thumbnail.isFile() && SystemClock.elapsedRealtime() < deadline) Thread.sleep(50);
      runTestOnUiThread(
          () ->
              assertTrue(
                  "Inline thumbnail missing; screen="
                      + a.screen
                      + " rows="
                      + (a.adapter == null ? -1 : a.adapter.getCount())
                      + " lastVisible="
                      + (a.list == null ? -1 : a.list.getLastVisiblePosition())
                      + " active="
                      + (LinkService.observer == a),
                  thumbnail.isFile()));
      getInstrumentation().waitForIdleSync();
      runTestOnUiThread(
          () -> {
            assertNull("Automatic preview opened a viewer", a.photos.viewer);
            ImageView preview = (ImageView) find(a.list, "Open photo");
            assertNotNull(preview);
            assertNotNull(preview.getDrawable());
            assertTrue(preview.getWidth() <= a.dp(128));
            assertEquals(preview.getWidth(), preview.getHeight() * ((float) width / height), 2f);
            assertNotNull(find(a.list, caption));
            a.list.performItemClick(a.list.getChildAt(0), 0, 0);
          });
      if (asset != null) {
        Bitmap cached = BitmapFactory.decodeFile(thumbnail.getPath());
        assertNotNull(cached);
        assertEquals(0, Color.alpha(cached.getPixel(8, 8)));
        assertEquals(128, Color.alpha(cached.getPixel(cached.getWidth() / 2, 8)));
        assertEquals(255, Color.alpha(cached.getPixel(cached.getWidth() - 8, 8)));
        int middle = cached.getPixel(cached.getWidth() / 2, 8);
        assertEquals(36, Color.red(middle), 4);
        assertEquals(180, Color.green(middle), 4);
        assertEquals(60, Color.blue(middle), 4);
        cached.recycle();
      }
      if (asset != null && asset.endsWith(".webp")) {
        Bitmap original = StickerWebp.read(file, 1536);
        assertNotNull(original);
        int opaque = original.getPixel(420, 100);
        if (asset.equals("sticker-lossless.webp"))
          assertEquals(Color.argb(255, 36, 180, 60), opaque);
        assertEquals(128, Color.alpha(original.getPixel(240, 100)));
        original.recycle();
        Bitmap scaled = StickerWebp.read(file, 48);
        assertNotNull(scaled);
        assertEquals(48, scaled.getWidth());
        assertEquals(48, scaled.getHeight());
        assertEquals(128, Color.alpha(scaled.getPixel(24, 4)));
        scaled.recycle();
      }
      boolean[] loaded = {false};
      deadline = SystemClock.elapsedRealtime() + 10000;
      while (!loaded[0] && SystemClock.elapsedRealtime() < deadline) {
        runTestOnUiThread(
            () -> {
              if (a.photos.viewer == null) return;
              SubsamplingScaleImageView image =
                  (SubsamplingScaleImageView)
                      find(a.photos.viewer.getWindow().getDecorView(), "Full size photo");
              loaded[0] =
                  image != null
                      && image.isReady()
                      && image.getSWidth() == width
                      && image.getSHeight() == height;
              if (loaded[0]) assertTrue(image.getWidth() > a.dp(128));
            });
        Thread.sleep(50);
      }
      assertTrue("Viewer did not open the original resolution", loaded[0]);
      runTestOnUiThread(() -> a.photos.viewer.onBackPressed());
      getInstrumentation().waitForIdleSync();
      runTestOnUiThread(
          () -> {
            assertNull(a.photos.viewer);
            assertEquals("thread", a.screen);
          });
    } finally {
      file.delete();
      thumbnail.delete();
    }
  }

  private void checkNotice(
      MainActivity a, JSONObject event, String title, String body, boolean sender, boolean text) {
    Notification notice = LinkService.messageNotice(a, event);
    View view = notice.contentView.apply(a, null);
    assertNotNull(find(view, title));
    assertNotNull(find(view, body));
    assertEquals(sender, find(view, "Fixture sender") != null);
    assertEquals(text, find(view, "Fixture message") != null);
  }

  public void testNotificationMenuPreviews() throws Throwable {
    MainActivity a = getActivity();
    SharedPreferences prefs = a.getSharedPreferences("settings", 0);
    assertFalse("Use an unlinked test installation", LinkService.linked(a));
    JSONObject event =
        new JSONObject().put("sender", "Fixture sender").put("preview", "Fixture message");
    runTestOnUiThread(
        () -> {
          prefs.edit().clear().commit();
          AlertDialog settings = a.settings();
          try {
            checkNotice(a, event, "Fixture sender", "Fixture message", true, true);
            View root = settings.getWindow().getDecorView();
            find(root, "Sender only").performClick();
            checkNotice(a, event, "Fixture sender", "New message", true, false);
            find(root, "Hide sender and message").performClick();
            checkNotice(a, event, "KiriSignal", "New message", false, false);
            find(root, "Message notifications").performClick();
            assertFalse(prefs.getBoolean("notify", true));
            assertFalse(find(root, "Sender and message").isEnabled());
            settings.dismiss();
            settings = a.settings();
            android.widget.RadioButton hidden =
                (android.widget.RadioButton)
                    find(settings.getWindow().getDecorView(), "Hide sender and message");
            assertTrue(hidden.isChecked());
          } finally {
            settings.dismiss();
            prefs.edit().clear().commit();
          }
        });
  }
}
