package app.toss;

import android.Manifest;
import android.app.*;
import android.content.*;
import android.content.pm.PackageManager;
import android.net.Uri;
import android.os.*;
import android.webkit.*;
import android.widget.Toast;
import java.util.ArrayList;

/** Shows the shared Toss interface and connects it to Android features. */
public class Main extends Activity {
    private WebView web;
    private ValueCallback<Uri[]> picking;
    private final Handler ui = new Handler(Looper.getMainLooper());
    private int notes = 10;
    private String shown;

    @Override protected void onCreate(Bundle b) {
        super.onCreate(b);
        startForegroundService(new Intent(this, Engine.class));
        ArrayList<String> ask = new ArrayList<>();
        for (String p : new String[]{Manifest.permission.READ_EXTERNAL_STORAGE, Manifest.permission.WRITE_EXTERNAL_STORAGE, "android.permission.POST_NOTIFICATIONS"})
            if (checkSelfPermission(p) != PackageManager.PERMISSION_GRANTED) ask.add(p);
        if (!ask.isEmpty()) requestPermissions(ask.toArray(new String[0]), 2);
        web = new WebView(this);
        web.getSettings().setJavaScriptEnabled(true);
        web.getSettings().setMediaPlaybackRequiresUserGesture(false);
        web.addJavascriptInterface(new Bridge(), "Android");
        web.setWebViewClient(new WebViewClient() {
            @Override public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest r) { return true; }
        });
        web.setWebChromeClient(new WebChromeClient() {
            @Override public boolean onShowFileChooser(WebView v, ValueCallback<Uri[]> cb, FileChooserParams p) {
                if (picking != null) picking.onReceiveValue(null);
                picking = cb;
                Intent i = new Intent(Intent.ACTION_GET_CONTENT).setType("*/*").addCategory(Intent.CATEGORY_OPENABLE)
                    .putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true);
                try {
                    startActivityForResult(i, 1);
                    return true;
                } catch (ActivityNotFoundException e) {
                    picking = null;
                    return false;
                }
            }
        });
        setContentView(web);
        load();
    }

    /** Shows the engine's page, and shows it again if the engine was restarted. */
    private void load() {
        if (isDestroyed()) return;
        String url = Engine.url;
        if (url != null && !url.equals(shown)) web.loadUrl(shown = url);
        if (url == null && Engine.error != null) Toast.makeText(this, Engine.error, Toast.LENGTH_LONG).show();
        else ui.postDelayed(this::load, shown == null ? 100 : 700);
    }

    @Override protected void onActivityResult(int req, int res, Intent d) {
        if (req != 1 || picking == null) return;
        Uri[] out = null;
        if (res == RESULT_OK && d != null) {
            ClipData c = d.getClipData();
            if (c != null) {
                out = new Uri[c.getItemCount()];
                for (int i = 0; i < out.length; i++) out[i] = c.getItemAt(i).getUri();
            } else if (d.getData() != null) out = new Uri[]{d.getData()};
        }
        picking.onReceiveValue(out);
        picking = null;
    }

    /** Back closes an open dialog first, then leaves the app running. */
    @Override public void onBackPressed() {
        web.evaluateJavascript("window.closeDialog ? closeDialog() : false", r -> { if (!"true".equals(r)) moveTaskToBack(true); });
    }

    @Override protected void onDestroy() {
        web.destroy();
        super.onDestroy();
    }

    private class Bridge {
        @JavascriptInterface public void openGitHub() {
            ui.post(() -> {
                try {
                    startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse("https://github.com/MuhammadAfridi1")));
                } catch (ActivityNotFoundException e) {
                    Toast.makeText(Main.this, "github.com/MuhammadAfridi1", Toast.LENGTH_LONG).show();
                }
            });
        }

        @JavascriptInterface public void openFolder() {
            ui.post(() -> {
                try {
                    startActivity(new Intent(DownloadManager.ACTION_VIEW_DOWNLOADS));
                } catch (ActivityNotFoundException e) {
                    Toast.makeText(Main.this, "Your files are in Download/Toss", Toast.LENGTH_LONG).show();
                }
            });
        }

        @JavascriptInterface public void notify(String title, String text) {
            getSystemService(NotificationManager.class).notify(notes++, new Notification.Builder(Main.this, "new")
                .setSmallIcon(android.R.drawable.stat_sys_download_done).setContentTitle(title).setContentText(text)
                .setAutoCancel(true).setContentIntent(Engine.open(Main.this)).build());
        }
    }
}
