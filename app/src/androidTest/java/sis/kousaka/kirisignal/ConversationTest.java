package sis.kousaka.kirisignal;

import android.content.SharedPreferences;
import android.test.ActivityInstrumentationTestCase2;
import android.view.View;
import android.view.ViewGroup;
import android.widget.TextView;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/** Feed presentation events on the UI thread without creating protocol credentials. */
public final class ConversationTest extends ActivityInstrumentationTestCase2<MainActivity> {
  public ConversationTest() {
    super(MainActivity.class);
  }

  private TextView findText(View view, String value) {
    if (view instanceof TextView && value.contentEquals(((TextView) view).getText()))
      return (TextView) view;
    if (view instanceof ViewGroup) {
      ViewGroup group = (ViewGroup) view;
      for (int i = 0; i < group.getChildCount(); i++) {
        TextView found = findText(group.getChildAt(i), value);
        if (found != null) return found;
      }
    }
    return null;
  }

  public void testActivityUsesDeviceDefault() throws Exception {
    MainActivity a = getActivity();
    assertEquals(
        android.R.style.Theme_DeviceDefault,
        a.getPackageManager().getActivityInfo(a.getComponentName(), 0).getThemeResource());
  }

  public void testHistoryBannerFollowsImportAndConnection() throws Throwable {
    MainActivity a = getActivity();
    getInstrumentation().waitForIdleSync();
    runTestOnUiThread(
        () -> {
          LinkService service = new LinkService();
          String previous = LinkService.status;
          try {
            service.received(LinkService.newEvent("status", "text", "Connected"));
            service.received(
                LinkService.newEvent("historyStatus", "text", "Importing linked-device history"));
            assertEquals(
                "Connected · Importing linked-device history", a.banner.getText().toString());
            service.received(LinkService.newEvent("status", "text", "Reconnecting"));
            assertEquals("Reconnecting", a.banner.getText().toString());
            service.received(LinkService.newEvent("historyStatus", "text", ""));
            assertEquals("Reconnecting", a.banner.getText().toString());
            service.received(LinkService.newEvent("status", "text", "Connected"));
            assertEquals("Connected", a.banner.getText().toString());
            service.received(
                LinkService.newEvent("historyStatus", "text", "Importing linked-device history"));
            service.received(LinkService.newEvent("historyStatus", "text", ""));
            assertEquals("Connected", a.banner.getText().toString());
            a.draw();
            assertEquals("Connected", a.banner.getText().toString());
          } finally {
            service.received(LinkService.newEvent("historyStatus", "text", ""));
            service.received(LinkService.newEvent("status", "text", previous));
          }
        });
  }

  public void testCachedThreadPresentation() throws Throwable {
    MainActivity activity = getActivity();
    getInstrumentation().waitForIdleSync();
    runTestOnUiThread(
        () -> {
          SharedPreferences device = activity.getSharedPreferences("device", 0);
          assertFalse("Use an unlinked test installation", device.getBoolean("linked", false));
          // The service never sees this display flag. This entire fixture runs in one UI callback.
          device.edit().putBoolean("linked", true).commit();
          try {
            activity.draw();
            String chat = "cbee07a2-4b42-4806-9eed-06de80c29cdc";
            JSONObject contact = new JSONObject().put("chat", chat).put("title", "Test contact");
            activity.event(
                new JSONObject().put("event", "list").put("rows", new JSONArray().put(contact)));
            assertEquals(1, activity.adapter.getCount());
            View row = activity.adapter.getView(0, null, activity.list);
            assertNotNull(findText(row, "Test contact"));
            activity.list.performItemClick(row, 0, 0);
            assertEquals(chat, activity.chat);
            assertEquals("thread", activity.screen);
            assertTrue(activity.send.isEnabled());
            JSONObject incoming =
                new JSONObject()
                    .put("id", 1)
                    .put("ts", 1)
                    .put("body", "Received fixture")
                    .put("state", "Received");
            JSONObject outgoing =
                new JSONObject()
                    .put("id", 2)
                    .put("ts", 2)
                    .put("body", "Queued fixture")
                    .put("ours", 1)
                    .put("state", "Queued");
            activity.event(
                new JSONObject()
                    .put("event", "history")
                    .put("chat", chat)
                    .put("rows", new JSONArray().put(incoming).put(outgoing)));
            assertEquals(2, activity.adapter.getCount());
            android.util.TypedValue appearance = new android.util.TypedValue();
            assertTrue(
                activity
                    .getTheme()
                    .resolveAttribute(android.R.attr.textAppearanceMedium, appearance, true));
            TextView expected = new TextView(activity);
            expected.setTextAppearance(activity, appearance.resourceId);
            for (int i = 0; i < 2; i++) {
              TextView body =
                  findText(
                      activity.adapter.getView(i, null, activity.list),
                      i == 0 ? "Received fixture" : "Queued fixture");
              assertNotNull(body);
              assertEquals(expected.getCurrentTextColor(), body.getCurrentTextColor());
              assertEquals(expected.getTextSize(), body.getTextSize(), 0f);
            }
            activity.composer.setText("Unsent draft");
            activity.onBackPressed();
            assertEquals("home", activity.screen);
          } catch (JSONException error) {
            throw new AssertionError(error);
          } finally {
            device.edit().remove("linked").commit();
            activity.draw();
          }
        });
  }
}
