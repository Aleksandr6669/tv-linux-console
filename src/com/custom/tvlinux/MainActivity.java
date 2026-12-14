package com.custom.tvlinux;

import android.annotation.SuppressLint;
import android.app.Activity;
import android.content.Intent;
import android.graphics.Color;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.view.KeyEvent;
import android.view.View;
import android.view.WindowManager;
import android.webkit.WebChromeClient;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Toast;

import java.net.HttpURLConnection;
import java.net.URL;

public class MainActivity extends Activity {
    private static final String LOCAL_URL = "http://127.0.0.1:7681/?mode=tv";
    private static final String HEALTH_URL = "http://127.0.0.1:7681/api/info";

    private WebView webView;
    private VoiceBridge voiceBridge;
    private final Handler handler = new Handler(Looper.getMainLooper());
    private volatile boolean loaded = false;
    private long lastBackPressMs = 0L;

    @SuppressLint("SetJavaScriptEnabled")
    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);

        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        hideSystemUI();

        startLinuxService();

        webView = new WebView(this);
        webView.setBackgroundColor(Color.parseColor("#0a0c10"));
        webView.setFocusable(true);
        webView.setFocusableInTouchMode(true);

        WebSettings s = webView.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setDatabaseEnabled(true);
        s.setCacheMode(WebSettings.LOAD_NO_CACHE);
        s.setAllowFileAccess(false);
        s.setMediaPlaybackRequiresUserGesture(false);

        voiceBridge = new VoiceBridge(this, webView);
        webView.addJavascriptInterface(voiceBridge, "AndroidVoice");

        webView.setWebChromeClient(new WebChromeClient());
        webView.setWebViewClient(new WebViewClient());

        setContentView(webView);
        webView.requestFocus();

        waitForDaemonAndLoad();
    }

    @Override
    protected void onResume() {
        super.onResume();
        hideSystemUI();
        if (webView != null) {
            webView.requestFocus();
        }
    }

    @Override
    protected void onDestroy() {
        if (voiceBridge != null) {
            voiceBridge.destroy();
        }
        super.onDestroy();
    }

    @Override
    public void onRequestPermissionsResult(int requestCode, String[] permissions, int[] grantResults) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults);
        if (voiceBridge != null) {
            voiceBridge.onPermissionResult(requestCode, grantResults);
        }
    }

    @Override
    protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        super.onActivityResult(requestCode, resultCode, data);
        if (voiceBridge != null) {
            voiceBridge.onActivityResult(requestCode, resultCode, data);
        }
    }

    private void startLinuxService() {
        Intent svc = new Intent(this, LinuxService.class);
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            startForegroundService(svc);
        } else {
            startService(svc);
        }
    }

    private void waitForDaemonAndLoad() {
        new Thread(() -> {
            for (int i = 0; i < 60 && !isFinishing() && !loaded; i++) {
                try {
                    HttpURLConnection conn = (HttpURLConnection) new URL(HEALTH_URL).openConnection();
                    conn.setConnectTimeout(400);
                    conn.setReadTimeout(400);
                    int code = conn.getResponseCode();
                    conn.disconnect();
                    if (code == 200) {
                        loaded = true;
                        handler.post(() -> {
                            if (!isFinishing() && webView != null) {
                                webView.loadUrl(LOCAL_URL);
                                webView.requestFocus();
                            }
                        });
                        return;
                    }
                } catch (Throwable ignored) {}
                try { Thread.sleep(250); } catch (InterruptedException ignored) { break; }
            }
            if (!loaded && !isFinishing()) {
                handler.post(() -> {
                    if (webView != null) {
                        webView.loadUrl(LOCAL_URL);
                    }
                });
            }
        }, "daemon-health-wait").start();
    }

    @Override
    public boolean dispatchKeyEvent(KeyEvent event) {
        if (event.getAction() == KeyEvent.ACTION_DOWN) {
            int code = event.getKeyCode();
            // Remote Search / Voice / Assist button triggers voice assistant directly
            if (code == KeyEvent.KEYCODE_SEARCH
                    || code == KeyEvent.KEYCODE_ASSIST
                    || code == KeyEvent.KEYCODE_VOICE_ASSIST) {
                if (voiceBridge != null) {
                    voiceBridge.startListening();
                }
                return true;
            }
            if (code == KeyEvent.KEYCODE_MENU
                    || code == KeyEvent.KEYCODE_INFO
                    || code == KeyEvent.KEYCODE_SETTINGS
                    || code == KeyEvent.KEYCODE_GUIDE
                    || code == KeyEvent.KEYCODE_F1
                    || (code == KeyEvent.KEYCODE_DPAD_CENTER && event.getRepeatCount() == 5)) {
                if (webView != null) {
                    webView.evaluateJavascript("window.__tvToggleMenu && window.__tvToggleMenu();", null);
                }
                return true;
            }
        }
        return super.dispatchKeyEvent(event);
    }

    @Override
    public void onBackPressed() {
        if (voiceBridge != null) {
            voiceBridge.stopSpeaking();
        }
        if (webView != null) {
            webView.evaluateJavascript(
                    "(function(){ return !!(window.__tvHandleBack && window.__tvHandleBack()); })()",
                    value -> {
                        if ("true".equals(value)) {
                            return;
                        }
                        long now = System.currentTimeMillis();
                        if (now - lastBackPressMs < 2000) {
                            moveTaskToBack(true);
                        } else {
                            lastBackPressMs = now;
                            Toast.makeText(MainActivity.this, "Нажми Назад ещё раз чтобы свернуть (Linux и ассистент продолжат работать в фоне)", Toast.LENGTH_SHORT).show();
                        }
                    }
            );
        } else {
            super.onBackPressed();
        }
    }

    private void hideSystemUI() {
        View decor = getWindow().getDecorView();
        decor.setSystemUiVisibility(
                View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY
                        | View.SYSTEM_UI_FLAG_FULLSCREEN
                        | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
                        | View.SYSTEM_UI_FLAG_LAYOUT_STABLE
                        | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN
                        | View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION
        );
    }
}
