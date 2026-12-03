sticker_jni := $(call my-dir)
include $(WEBP_SOURCE)/Android.mk
LOCAL_PATH := $(sticker_jni)
include $(CLEAR_VARS)
LOCAL_MODULE := kiriwebp
LOCAL_SRC_FILES := sticker_webp.c
LOCAL_CFLAGS := -Wall -Wextra -Werror -fvisibility=hidden
LOCAL_STATIC_LIBRARIES := webpdecoder_static
# r16b hashes absolute debug source paths before stripping.
LOCAL_LDLIBS := -ljnigraphics -Wl,--build-id=none
include $(BUILD_SHARED_LIBRARY)
