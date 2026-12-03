package sis.kousaka.kirisignal;

import android.content.*;

public final class Boot extends BroadcastReceiver {
  public void onReceive(Context context, Intent action) {
    if (Intent.ACTION_BOOT_COMPLETED.equals(action.getAction()) && LinkService.linked(context))
      context.startService(new Intent(context, LinkService.class));
  }
}
