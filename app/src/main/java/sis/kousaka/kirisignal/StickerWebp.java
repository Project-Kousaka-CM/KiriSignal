package sis.kousaka.kirisignal;

import android.graphics.Bitmap;
import java.io.DataInputStream;
import java.io.File;
import java.io.FileInputStream;
import java.io.IOException;

/** RIFF sniffing also works for extensionless downloads and legacy sticker MIME defaults. */
final class StickerWebp {
  private StickerWebp() {}

  static boolean needsDecoder(File file) {
    if (file.length() < 16) return false;
    try (DataInputStream in = new DataInputStream(new FileInputStream(file))) {
      if (in.readInt() != 0x52494646) return false; // RIFF
      in.readInt();
      if (in.readInt() != 0x57454250) return false; // WEBP
      int chunk = in.readInt();
      return chunk == 0x5650384c || chunk == 0x56503858; // VP8L or VP8X
    } catch (IOException ignored) {
      return false;
    }
  }

  static Bitmap read(File file, int maxEdge) {
    long size = file.length();
    if (size < 16 || size > 4 * 1024 * 1024) return null;
    try (DataInputStream in = new DataInputStream(new FileInputStream(file))) {
      byte[] bytes = new byte[(int) size];
      in.readFully(bytes);
      return decode(bytes, maxEdge);
    } catch (IOException | OutOfMemoryError ignored) {
      return null;
    }
  }

  static {
    System.loadLibrary("kiriwebp");
  }

  private static native Bitmap decode(byte[] bytes, int maxEdge);

  // Called by JNI after validating the dimensions.
  private static Bitmap bitmap(int width, int height) {
    return Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888);
  }
}
