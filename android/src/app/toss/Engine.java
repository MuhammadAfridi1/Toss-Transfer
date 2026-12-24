package app.toss;

import android.app.*;
import android.content.*;
import android.media.MediaScannerConnection;
import android.net.wifi.WifiManager;
import android.os.*;
import android.util.Log;
import java.io.*;
import java.net.*;
import java.util.Collections;

/** Runs the shared Toss program and keeps it alive while the app is in the background. */
public class Engine extends Service {
    static volatile String url, error;
    private volatile java.lang.Process process;
    private volatile boolean stopping;
    private WifiManager.MulticastLock discovery;
    private WifiManager.WifiLock wifi;
    private PowerManager.WakeLock cpu;

    @Override public IBinder onBind(Intent i) { return null; }

    @Override public int onStartCommand(Intent i, int flags, int id) { return START_NOT_STICKY; }

    @Override public void onCreate() {
        NotificationManager nm = getSystemService(NotificationManager.class);
        nm.createNotificationChannel(new NotificationChannel("on", "Toss Transfer is running", NotificationManager.IMPORTANCE_LOW));
        nm.createNotificationChannel(new NotificationChannel("new", "Messages and files", NotificationManager.IMPORTANCE_HIGH));
        startForeground(1, new Notification.Builder(this, "on").setSmallIcon(android.R.drawable.stat_sys_upload_done)
            .setContentTitle("Toss Transfer is on").setContentText("Nearby devices can send to this phone. Swipe the app away to stop.")
            .setContentIntent(open(this)).build());
        WifiManager wm = getApplicationContext().getSystemService(WifiManager.class);
        discovery = wm.createMulticastLock("toss");
        discovery.acquire();
        wifi = wm.createWifiLock(WifiManager.WIFI_MODE_FULL_HIGH_PERF, "toss");
        wifi.acquire();
        cpu = getSystemService(PowerManager.class).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "toss:transfer");
        cpu.acquire();
        url = error = null;
        new Thread(() -> {
            // Restart the engine if the system ends it, unless it cannot start at all.
            while (!stopping) {
                run();
                boolean started = url != null;
                url = null;
                if (!started) break;
                SystemClock.sleep(1000);
            }
        }).start();
    }

    private void run() {
        String last = "";
        try {
            ProcessBuilder b = new ProcessBuilder(getApplicationInfo().nativeLibraryDir + "/libtoss.so",
                "-headless", "-config", new File(getFilesDir(), "toss").getPath()).redirectErrorStream(true);
            b.environment().put("TOSS_ANDROID", "1");
            b.environment().put("TOSS_NAME", Build.MODEL);
            b.environment().put("TOSS_DOWNLOADS", Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS).getPath());
            b.environment().put("TMPDIR", getCacheDir().getPath());
            b.environment().put("HOME", getFilesDir().getPath());
            process = b.start();
            new Thread(() -> feedAddresses(process.getOutputStream())).start();
            BufferedReader r = new BufferedReader(new InputStreamReader(process.getInputStream()));
            for (String s; (s = r.readLine()) != null; ) {
                if (s.startsWith("http://127.0.0.1:")) url = s;
                else if (s.startsWith("saved ")) MediaScannerConnection.scanFile(this, new String[]{s.substring(6)}, null, null);
                else {
                    last = s;
                    Log.w("Toss", s);
                }
            }
            Log.w("Toss", "engine ended with code " + process.waitFor());
        } catch (IOException | InterruptedException e) {
            last = e.getMessage();
        }
        if (url == null && !stopping) error = "Toss Transfer could not start. " + last;
    }

    /** Keeps the engine informed about this phone's network addresses. */
    private void feedAddresses(OutputStream out) {
        try {
            while (true) {
                StringBuilder line = new StringBuilder();
                for (NetworkInterface n : Collections.list(NetworkInterface.getNetworkInterfaces()))
                    if (n.isUp() && !n.isLoopback()) for (InterfaceAddress a : n.getInterfaceAddresses())
                        if (a.getAddress() instanceof Inet4Address)
                            line.append(n.getName()).append(' ').append(a.getAddress().getHostAddress()).append('/').append(a.getNetworkPrefixLength()).append(',');
                out.write(line.append('\n').toString().getBytes());
                out.flush();
                Thread.sleep(3000);
            }
        } catch (IOException | InterruptedException e) {
            // The engine has ended.
        }
    }

    static PendingIntent open(Context c) {
        return PendingIntent.getActivity(c, 0, new Intent(c, Main.class), PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
    }

    @Override public void onTaskRemoved(Intent i) { stopSelf(); }

    @Override public void onDestroy() {
        stopping = true;
        url = null;
        if (process != null) process.destroy();
        cpu.release();
        wifi.release();
        discovery.release();
    }
}
