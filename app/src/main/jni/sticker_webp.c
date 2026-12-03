// SPDX-License-Identifier: AGPL-3.0-only
#include <android/bitmap.h>
#include <jni.h>
#include <stdint.h>
#include "webp/decode.h"

// Decode into Android's premultiplied RGBA bitmap. Our caller supplies a
// bounded, immutable input array and an edge limit for the display surface.
JNIEXPORT jobject JNICALL
Java_sis_kousaka_kirisignal_StickerWebp_decode(JNIEnv *env, jclass type,
                                               jbyteArray bytes, jint edge) {
    if (bytes == NULL || edge < 1 || edge > 2048) return NULL;
    jsize length = (*env)->GetArrayLength(env, bytes);
    if (length < 12 || length > 4 * 1024 * 1024) return NULL;
    jbyte *data = (*env)->GetByteArrayElements(env, bytes, NULL);
    if (data == NULL) return NULL;

    jobject result = NULL;
    WebPDecoderConfig config;
    if (!WebPInitDecoderConfig(&config)) goto release;
    if (WebPGetFeatures((uint8_t *)data, length, &config.input) != VP8_STATUS_OK ||
        config.input.has_animation ||
        (int64_t)config.input.width * config.input.height > 8 * 1024 * 1024) goto release;
    int w = config.input.width, h = config.input.height;
    int longest = w > h ? w : h;
    if (longest > edge) {
        w = (w * edge + longest / 2) / longest;
        h = (h * edge + longest / 2) / longest;
        config.options.use_scaling = 1;
        config.options.scaled_width = w = w > 0 ? w : 1;
        config.options.scaled_height = h = h > 0 ? h : 1;
    }
    jmethodID allocate = (*env)->GetStaticMethodID(env, type, "bitmap", "(II)Landroid/graphics/Bitmap;");
    if (allocate == NULL) goto release;
    jobject bitmap = (*env)->CallStaticObjectMethod(env, type, allocate, w, h);
    if ((*env)->ExceptionCheck(env) || bitmap == NULL) goto release;

    AndroidBitmapInfo info;
    void *pixels;
    if (AndroidBitmap_getInfo(env, bitmap, &info) != ANDROID_BITMAP_RESULT_SUCCESS ||
        info.format != ANDROID_BITMAP_FORMAT_RGBA_8888 ||
        AndroidBitmap_lockPixels(env, bitmap, &pixels) != ANDROID_BITMAP_RESULT_SUCCESS) goto release;
    config.output.colorspace = MODE_rgbA;
    config.output.is_external_memory = 1;
    config.output.u.RGBA.rgba = pixels;
    config.output.u.RGBA.stride = info.stride;
    config.output.u.RGBA.size = (size_t)info.stride * h;
    if (WebPDecode((uint8_t *)data, length, &config) == VP8_STATUS_OK) result = bitmap;
    WebPFreeDecBuffer(&config.output);
    AndroidBitmap_unlockPixels(env, bitmap);
release:
    (*env)->ReleaseByteArrayElements(env, bytes, data, JNI_ABORT);
    return result;
}
