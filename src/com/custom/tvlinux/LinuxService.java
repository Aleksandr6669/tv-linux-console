package com.custom.tvlinux;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.net.wifi.WifiManager;
import android.os.Build;
import android.os.IBinder;
import android.os.PowerManager;
import android.util.Log;

import java.io.BufferedReader;
import java.io.File;
import java.io.InputStreamReader;
import java.util.Arrays;
import java.util.List;

public class LinuxService extends Service {
    private static final String TAG = "TVLinuxService";
    private static final String CHANNEL_ID = "tv_linux_daemon";
    private static final int NOTIF_ID = 1001;

    private volatile boolean running = false;
    private volatile Process daemonProcess = null;
    private Thread supervisorThread = null;
    private PowerManager.WakeLock wakeLock = null;
    private WifiManager.WifiLock wifiLock = null;

    @Override
    public void onCreate() {
        super.onCreate();
        startForegroundCompat();
        acquireLocks();
        startDaemonSupervisor();
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        if (!running) {
            startDaemonSupervisor();
        }
        return START_STICKY;
    }

    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }

    @Override
    public void onDestroy() {
        running = false;
        Process p = daemonProcess;
        if (p != null) {
            p.destroy();
        }
        releaseLocks();
        super.onDestroy();
    }

    private void startForegroundCompat() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            NotificationChannel ch = new NotificationChannel(
                    CHANNEL_ID,
                    "TV Linux Console",
                    NotificationManager.IMPORTANCE_LOW
            );
            NotificationManager nm = (NotificationManager) getSystemService(Context.NOTIFICATION_SERVICE);
            if (nm != null) {
                nm.createNotificationChannel(ch);
            }
        }

        Intent launch = new Intent(this, MainActivity.class);
        launch.setFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP | Intent.FLAG_ACTIVITY_CLEAR_TOP);
        int piFlags = PendingIntent.FLAG_UPDATE_CURRENT;
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) {
            piFlags |= PendingIntent.FLAG_IMMUTABLE;
        }
        PendingIntent pi = PendingIntent.getActivity(this, 0, launch, piFlags);

        Notification.Builder nb = Build.VERSION.SDK_INT >= Build.VERSION_CODES.O
                ? new Notification.Builder(this, CHANNEL_ID)
                : new Notification.Builder(this);

        Notification notif = nb
                .setContentTitle("TV Linux")
                .setContentText("Linux + Tailscale + SSH (:8022) + Web (:7681)")
                .setSmallIcon(R.drawable.ic_launcher)
                .setContentIntent(pi)
                .setOngoing(true)
                .build();

        startForeground(NOTIF_ID, notif);
    }

    private void acquireLocks() {
        try {
            PowerManager pm = (PowerManager) getSystemService(Context.POWER_SERVICE);
            if (pm != null) {
                wakeLock = pm.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "TVLinux::DaemonLock");
                wakeLock.acquire();
            }
        } catch (Throwable t) {
            Log.w(TAG, "WakeLock failed", t);
        }
        try {
            WifiManager wm = (WifiManager) getApplicationContext().getSystemService(Context.WIFI_SERVICE);
            if (wm != null) {
                wifiLock = wm.createWifiLock(WifiManager.WIFI_MODE_FULL_HIGH_PERF, "TVLinux::WifiLock");
                wifiLock.acquire();
            }
        } catch (Throwable t) {
            Log.w(TAG, "WifiLock failed", t);
        }
    }

    private void releaseLocks() {
        try {
            if (wakeLock != null && wakeLock.isHeld()) wakeLock.release();
        } catch (Throwable ignored) {}
        try {
            if (wifiLock != null && wifiLock.isHeld()) wifiLock.release();
        } catch (Throwable ignored) {}
    }

    private void startDaemonSupervisor() {
        running = true;
        supervisorThread = new Thread(() -> {
            File dataDir = new File(getFilesDir(), "linux");
            File webDir = new File(getFilesDir(), "web");
            File scriptsDir = new File(getFilesDir(), "scripts");

            try {
                AssetSync.syncFolder(getApplicationContext(), "web", webDir);
                AssetSync.syncFolder(getApplicationContext(), "scripts", scriptsDir);
            } catch (Throwable t) {
                Log.e(TAG, "Asset extraction failed", t);
            }

            String nativeDir = getApplicationInfo().nativeLibraryDir;
            File daemonBin = new File(nativeDir, "libtvlinuxd.so");

            while (running) {
                try {
                    if (!daemonBin.exists()) {
                        Log.e(TAG, "Missing native daemon binary: " + daemonBin.getAbsolutePath());
                        Thread.sleep(5000);
                        continue;
                    }
                    List<String> cmd = Arrays.asList(
                            daemonBin.getAbsolutePath(),
                            "--data-dir", dataDir.getAbsolutePath(),
                            "--native-lib-dir", nativeDir,
                            "--web-dir", webDir.getAbsolutePath(),
                            "--scripts-dir", scriptsDir.getAbsolutePath(),
                            "--listen", "0.0.0.0:7681"
                    );
                    ProcessBuilder pb = new ProcessBuilder(cmd);
                    pb.redirectErrorStream(true);
                    Process p = pb.start();
                    daemonProcess = p;

                    try (BufferedReader br = new BufferedReader(new InputStreamReader(p.getInputStream()))) {
                        String line;
                        while ((line = br.readLine()) != null) {
                            Log.i(TAG, "[tvlinuxd] " + line);
                        }
                    }
                    int code = p.waitFor();
                    Log.w(TAG, "tvlinuxd exited with code " + code);
                } catch (Throwable t) {
                    Log.e(TAG, "tvlinuxd supervisor error", t);
                }
                if (running) {
                    try { Thread.sleep(2000); } catch (InterruptedException ignored) { break; }
                }
            }
        }, "tvlinuxd-supervisor");
        supervisorThread.start();
    }
}
