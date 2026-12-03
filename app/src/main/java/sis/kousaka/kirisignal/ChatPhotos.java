package sis.kousaka.kirisignal;

import android.app.Dialog;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.Matrix;
import android.net.Uri;
import android.support.media.ExifInterface;
import android.util.LruCache;
import android.view.ViewGroup;
import android.view.WindowManager;
import android.widget.ImageView;
import android.widget.LinearLayout;
import com.davemorrissey.labs.subscaleview.ImageSource;
import com.davemorrissey.labs.subscaleview.SubsamplingScaleImageView;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import org.json.JSONObject;

/** Loads only visible photo previews. A separate, explicit tap opens the original. */
final class ChatPhotos {
  private final MainActivity activity;
  private final File directory;
  private final ExecutorService decoder = Executors.newSingleThreadExecutor();
  private final LruCache<Long, Bitmap> images =
      new LruCache<Long, Bitmap>(1024 * 1024) {
        protected int sizeOf(Long id, Bitmap b) {
          return b.getByteCount();
        }
      };
  private final LruCache<Long, Boolean> unavailable = new LruCache<Long, Boolean>(100);
  private long fetching, decoding, opening;
  private int generation;
  Dialog viewer;
  private final Runnable findVisible = this::loadNext;

  ChatPhotos(MainActivity activity) {
    this.activity = activity;
    directory = LinkService.data(activity);
  }

  static boolean isPhoto(JSONObject row) {
    return row != null
        && row.optString("mime").startsWith("image/")
        && (row.optInt("downloadable") == 1 || uploadName(row) != null);
  }

  private static String uploadName(JSONObject row) {
    String name = row.optString("upload");
    return row.optInt("ours") == 1 && name.startsWith("out-") && name.indexOf('/') < 0
        ? name
        : null;
  }

  private File original(JSONObject row) {
    File cache = new File(directory, "media-" + row.optLong("id"));
    String outgoing = uploadName(row);
    return !cache.isFile() && outgoing != null ? new File(directory, outgoing) : cache;
  }

  void bind(LinearLayout bubble, JSONObject row) {
    ImageView image = new ImageView(activity);
    image.setContentDescription("Open photo");
    image.setScaleType(ImageView.ScaleType.FIT_CENTER);
    Bitmap thumbnail = images.get(row.optLong("id"));
    if (thumbnail != null) {
      int edge = activity.dp(128);
      float ratio = (float) edge / Math.max(thumbnail.getWidth(), thumbnail.getHeight());
      image.setImageBitmap(thumbnail);
      bubble.addView(
          image,
          Math.max(1, Math.round(thumbnail.getWidth() * ratio)),
          Math.max(1, Math.round(thumbnail.getHeight() * ratio)));
    } else {
      image.setImageResource(android.R.drawable.ic_menu_gallery);
      image.setScaleType(ImageView.ScaleType.CENTER);
      bubble.addView(image, activity.dp(96), activity.dp(72));
    }
  }

  void schedule() {
    activity.handler.removeCallbacks(findVisible);
    activity.handler.postDelayed(findVisible, 80);
  }

  void retryVisible() {
    unavailable.evictAll();
    schedule();
  }

  private JSONObject row(long id) {
    if (!activity.screen.equals("thread") || activity.adapter == null) return null;
    for (int i = 0; i < activity.adapter.getCount(); i++) {
      JSONObject r = activity.adapter.rows.optJSONObject(i);
      if (isPhoto(r) && r.optLong("id") == id) return r;
    }
    return null;
  }

  private void loadNext() {
    if (LinkService.observer != activity
        || !activity.screen.equals("thread")
        || activity.list == null
        || activity.adapter == null
        || decoding != 0) return;
    int end = Math.min(activity.list.getLastVisiblePosition(), activity.adapter.getCount() - 1);
    for (int i = Math.max(0, activity.list.getFirstVisiblePosition()); i <= end; i++) {
      JSONObject r = activity.adapter.rows.optJSONObject(i);
      if (!isPhoto(r)) continue;
      long id = r.optLong("id");
      if (images.get(id) != null || unavailable.get(id) != null) continue;
      File thumb = new File(directory, "media-" + id + ".thumb");
      File source = original(r);
      if (thumb.isFile() || source.isFile()) {
        decode(id, thumb, source);
        return;
      }
      LinkService service = LinkService.active;
      if (fetching == 0
          && r.optInt("downloadable") == 1
          && service != null
          && service.process != null
          && service.online()) {
        fetching = id;
        request(id);
      }
    }
  }

  private void request(long id) {
    JSONObject command = activity.cmd("media");
    MainActivity.put(command, "id", id);
    MainActivity.put(command, "kind", "photo");
    LinkService.send(command);
  }

  private void decode(long id, File thumb, File source) {
    final int token = generation;
    decoding = id;
    decoder.execute(
        () -> {
          Bitmap bitmap = thumb.isFile() ? sample(thumb, 192) : null;
          File temp = null;
          if (bitmap == null && source.isFile()) {
            bitmap = sample(source, 192);
            if (bitmap != null) {
              try {
                temp = File.createTempFile("media-thumb-", ".tmp", directory);
                try (FileOutputStream out = new FileOutputStream(temp)) {
                  if (!bitmap.compress(Bitmap.CompressFormat.PNG, 100, out))
                    throw new IOException();
                }
              } catch (IOException ex) {
                if (temp != null) temp.delete();
                temp = null;
              }
            }
          }
          final File pending = temp;
          final Bitmap result = bitmap;
          activity.handler.post(
              () -> {
                try {
                  if (token != generation) return;
                  decoding = 0;
                  if (row(id) != null) {
                    if (result != null && (source.isFile() || thumb.isFile())) {
                      if (pending != null) pending.renameTo(thumb);
                      images.put(id, result);
                      activity.list.invalidateViews();
                    } else unavailable.put(id, true);
                  }
                  schedule();
                } finally {
                  if (pending != null) pending.delete();
                }
              });
        });
  }

  private static Bitmap sample(File file, int limit) {
    if (StickerWebp.needsDecoder(file)) return StickerWebp.read(file, limit);
    BitmapFactory.Options o = new BitmapFactory.Options();
    o.inJustDecodeBounds = true;
    BitmapFactory.decodeFile(file.getPath(), o);
    if (o.outWidth <= 0 || o.outHeight <= 0) return null;
    o.inSampleSize = 1;
    while (Math.max(o.outWidth, o.outHeight) / o.inSampleSize > limit) o.inSampleSize *= 2;
    o.inJustDecodeBounds = false;
    Bitmap photo = BitmapFactory.decodeFile(file.getPath(), o);
    if (photo == null || file.getName().endsWith(".thumb")) return photo;
    try {
      ExifInterface exif = new ExifInterface(file.getPath());
      int orientation = exif.getAttributeInt(ExifInterface.TAG_ORIENTATION, 1);
      int angle = orientation == 3 ? 180 : orientation == 6 ? 90 : orientation == 8 ? 270 : 0;
      if (angle != 0) {
        Matrix rotation = new Matrix();
        rotation.setRotate(angle);
        return Bitmap.createBitmap(
            photo, 0, 0, photo.getWidth(), photo.getHeight(), rotation, true);
      }
    } catch (IOException ignored) {
    }
    return photo;
  }

  void tap(JSONObject r) {
    long id = r.optLong("id");
    unavailable.remove(id);
    File file = original(r);
    if (file.isFile()) {
      opening = 0;
      open(file);
    } else if (r.optInt("downloadable") == 1
        && LinkService.active != null
        && LinkService.active.process != null) {
      opening = id;
      if (fetching != id) request(id);
    } else activity.toast("Photo unavailable");
  }

  boolean mediaEvent(JSONObject event) {
    long id = event.optLong("id");
    JSONObject r = row(id);
    if (id == fetching) fetching = 0;
    if (r == null) {
      if (id == opening) opening = 0;
      schedule();
      return event.optBoolean("photo");
    }
    boolean error = event.optString("event").equals("mediaError");
    if (error) unavailable.put(id, true);
    if (id == opening) {
      opening = 0;
      if (error) activity.toast("Could not load photo. Tap to retry.");
      else open(original(r));
    }
    schedule();
    return true;
  }

  private void open(File file) {
    if (viewer != null) viewer.dismiss();
    final Dialog dialog =
        new Dialog(activity, android.R.style.Theme_DeviceDefault_NoActionBar_Fullscreen);
    final SubsamplingScaleImageView image = new SubsamplingScaleImageView(dialog.getContext());
    image.setContentDescription("Full size photo");
    image.setOrientation(SubsamplingScaleImageView.ORIENTATION_USE_EXIF);
    image.setMaxTileSize(512);
    image.setDoubleTapZoomScale(1f);
    dialog.getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
    dialog.setContentView(image, new ViewGroup.LayoutParams(-1, -1));
    dialog.setOnDismissListener(
        d -> {
          image.recycle();
          if (viewer == dialog) viewer = null;
        });
    image.setOnImageEventListener(
        new SubsamplingScaleImageView.DefaultOnImageEventListener() {
          @Override
          public void onImageLoadError(Exception error) {
            if (viewer == dialog) {
              dialog.dismiss();
              activity.toast("Could not display this photo");
            }
          }
        });
    viewer = dialog;
    dialog.show();
    decoder.execute(
        () -> {
          boolean webp = StickerWebp.needsDecoder(file);
          Bitmap bitmap = webp ? StickerWebp.read(file, 1536) : null;
          activity.handler.post(
              () -> {
                if (viewer != dialog) {
                  if (bitmap != null) bitmap.recycle();
                } else if (!webp) {
                  image.setImage(ImageSource.uri(Uri.fromFile(file)));
                } else if (bitmap != null) {
                  image.setImage(ImageSource.bitmap(bitmap));
                } else {
                  dialog.dismiss();
                  activity.toast("Could not display this image");
                }
              });
        });
  }

  void cancel() {
    generation++;
    activity.handler.removeCallbacks(findVisible);
    decoding = fetching = opening = 0;
    unavailable.evictAll();
    if (viewer != null) viewer.dismiss();
  }

  void clear() {
    cancel();
    images.evictAll();
  }

  void destroy() {
    clear();
    decoder.shutdown();
  }
}
