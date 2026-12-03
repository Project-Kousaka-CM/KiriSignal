package sis.kousaka.kirisignal;

import android.test.ActivityInstrumentationTestCase2;
import android.view.View;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.ImageView;

/** Unauthenticated emulator smoke test. A primary phone is never involved. */
public final class OnboardingTest extends ActivityInstrumentationTestCase2<MainActivity> {
  public OnboardingTest() {
    super(MainActivity.class);
  }

  private Button find(View v, String label) {
    if (v instanceof Button && label.contentEquals(((Button) v).getText())) return (Button) v;
    if (v instanceof ViewGroup) {
      ViewGroup group = (ViewGroup) v;
      for (int i = 0; i < group.getChildCount(); i++) {
        Button b = find(group.getChildAt(i), label);
        if (b != null) return b;
      }
    }
    return null;
  }

  private boolean image(View v) {
    if (v instanceof ImageView
        && "Signal device link code"
            .contentEquals(v.getContentDescription() == null ? "" : v.getContentDescription()))
      return true;
    if (v instanceof ViewGroup) {
      ViewGroup g = (ViewGroup) v;
      for (int i = 0; i < g.getChildCount(); i++) if (image(g.getChildAt(i))) return true;
    }
    return false;
  }

  public void testRequestAndCancel() throws Throwable {
    MainActivity a = getActivity();
    assertFalse("Use a fresh test installation", LinkService.linked(a));
    getInstrumentation().waitForIdleSync();
    runTestOnUiThread(
        () -> {
          Button b = find(a.root, "Create link code");
          assertNotNull(b);
          b.performClick();
        });
    final boolean[] shown = {false};
    long deadline = android.os.SystemClock.elapsedRealtime() + 75000;
    while (!shown[0] && android.os.SystemClock.elapsedRealtime() < deadline) {
      Thread.sleep(300);
      runTestOnUiThread(() -> shown[0] = image(a.root));
    }
    assertTrue("QR unavailable: " + LinkService.status, shown[0]);
    runTestOnUiThread(() -> find(a.root, "Cancel").performClick());
    getInstrumentation().waitForIdleSync();
    assertFalse(LinkService.linked(a));
  }
}
