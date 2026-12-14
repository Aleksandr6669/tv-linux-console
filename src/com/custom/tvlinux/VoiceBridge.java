package com.custom.tvlinux;

import android.Manifest;
import android.app.Activity;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.speech.RecognitionListener;
import android.speech.RecognizerIntent;
import android.speech.SpeechRecognizer;
import android.speech.tts.TextToSpeech;
import android.util.Log;
import android.webkit.JavascriptInterface;
import android.webkit.WebView;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Locale;

public class VoiceBridge {
    private static final String TAG = "TVVoiceBridge";
    public static final int REQ_RECORD_AUDIO = 4001;
    public static final int REQ_SPEECH_ACTIVITY = 4002;

    private final Activity activity;
    private final WebView webView;
    private final Handler mainHandler = new Handler(Looper.getMainLooper());

    private SpeechRecognizer recognizer;
    private TextToSpeech tts;
    private volatile boolean ttsReady = false;
    private volatile boolean muted = false;
    private volatile boolean listening = false;
    private volatile boolean pendingListenAfterPerm = false;

    public VoiceBridge(Activity activity, WebView webView) {
        this.activity = activity;
        this.webView = webView;
        initTTS();
    }

    private void initTTS() {
        try {
            tts = new TextToSpeech(activity.getApplicationContext(), status -> {
                if (status == TextToSpeech.SUCCESS) {
                    ttsReady = true;
                    try {
                        tts.setLanguage(new Locale("ru", "RU"));
                    } catch (Throwable ignored) {}
                }
            });
        } catch (Throwable t) {
            Log.w(TAG, "TTS init failed", t);
        }
    }

    @JavascriptInterface
    public boolean isAvailable() {
        return true;
    }

    @JavascriptInterface
    public void setMuted(boolean m) {
        muted = m;
        if (m) {
            stopSpeaking();
        }
    }

    @JavascriptInterface
    public void stopSpeaking() {
        mainHandler.post(() -> {
            if (tts != null) {
                try { tts.stop(); } catch (Throwable ignored) {}
            }
        });
    }

    @JavascriptInterface
    public void speak(String rawText) {
        if (muted || rawText == null || rawText.trim().isEmpty()) return;
        String clean = sanitizeForSpeech(rawText);
        if (clean.isEmpty()) return;

        mainHandler.post(() -> {
            if (!ttsReady || tts == null) return;
            try {
                boolean hasCyrillic = clean.matches(".*[\\u0400-\\u04FF].*");
                tts.setLanguage(hasCyrillic ? new Locale("ru", "RU") : Locale.US);
                tts.speak(clean, TextToSpeech.QUEUE_FLUSH, null, "tv-assistant-reply");
            } catch (Throwable t) {
                Log.w(TAG, "TTS speak failed", t);
            }
        });
    }

    @JavascriptInterface
    public void startListening() {
        mainHandler.post(() -> {
            stopSpeaking();
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) {
                if (activity.checkSelfPermission(Manifest.permission.RECORD_AUDIO) != PackageManager.PERMISSION_GRANTED) {
                    pendingListenAfterPerm = true;
                    activity.requestPermissions(new String[]{Manifest.permission.RECORD_AUDIO}, REQ_RECORD_AUDIO);
                    return;
                }
            }
            beginSpeechRecognition();
        });
    }

    @JavascriptInterface
    public void stopListening() {
        mainHandler.post(() -> {
            listening = false;
            if (recognizer != null) {
                try { recognizer.stopListening(); } catch (Throwable ignored) {}
            }
            emitJS("window.__onVoiceState && window.__onVoiceState('idle', '');");
        });
    }

    public void onPermissionResult(int requestCode, int[] grantResults) {
        if (requestCode == REQ_RECORD_AUDIO) {
            boolean granted = grantResults != null && grantResults.length > 0
                    && grantResults[0] == PackageManager.PERMISSION_GRANTED;
            if (granted && pendingListenAfterPerm) {
                pendingListenAfterPerm = false;
                beginSpeechRecognition();
            } else {
                pendingListenAfterPerm = false;
                emitJS("window.__onVoiceState && window.__onVoiceState('error', 'Нет доступа к микрофону');");
            }
        }
    }

    public void onActivityResult(int requestCode, int resultCode, Intent data) {
        if (requestCode != REQ_SPEECH_ACTIVITY) return;
        listening = false;
        if (resultCode == Activity.RESULT_OK && data != null) {
            ArrayList<String> matches = data.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS);
            if (matches != null && !matches.isEmpty()) {
                String text = matches.get(0);
                emitJS("window.__onVoiceFinal && window.__onVoiceFinal(" + JSONObject.quote(text) + ");");
                return;
            }
        }
        emitJS("window.__onVoiceState && window.__onVoiceState('idle', '');");
    }

    private void beginSpeechRecognition() {
        Intent intent = new Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH);
        intent.putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM);
        intent.putExtra(RecognizerIntent.EXTRA_LANGUAGE, "ru-RU");
        intent.putExtra(RecognizerIntent.EXTRA_PARTIAL_RESULTS, true);
        intent.putExtra(RecognizerIntent.EXTRA_MAX_RESULTS, 1);
        intent.putExtra(RecognizerIntent.EXTRA_PROMPT, "Говорите команду для Antigravity...");

        if (SpeechRecognizer.isRecognitionAvailable(activity)) {
            try {
                if (recognizer != null) {
                    recognizer.destroy();
                }
                recognizer = SpeechRecognizer.createSpeechRecognizer(activity);
                recognizer.setRecognitionListener(new RecognitionListener() {
                    @Override
                    public void onReadyForSpeech(Bundle params) {
                        listening = true;
                        emitJS("window.__onVoiceState && window.__onVoiceState('listening', 'Слушаю...');");
                    }
                    @Override public void onBeginningOfSpeech() {}
                    @Override public void onRmsChanged(float rmsdB) {}
                    @Override public void onBufferReceived(byte[] buffer) {}
                    @Override
                    public void onEndOfSpeech() {
                        listening = false;
                        emitJS("window.__onVoiceState && window.__onVoiceState('processing', 'Распознаю...');");
                    }
                    @Override
                    public void onError(int error) {
                        listening = false;
                        // Fallback to Android TV system voice Activity if background SpeechRecognizer is restricted
                        if (error == SpeechRecognizer.ERROR_INSUFFICIENT_PERMISSIONS
                                || error == SpeechRecognizer.ERROR_CLIENT
                                || error == SpeechRecognizer.ERROR_RECOGNIZER_BUSY) {
                            launchFallbackVoiceActivity(intent);
                            return;
                        }
                        emitJS("window.__onVoiceState && window.__onVoiceState('idle', '');");
                    }
                    @Override
                    public void onResults(Bundle results) {
                        listening = false;
                        ArrayList<String> list = results != null
                                ? results.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION) : null;
                        if (list != null && !list.isEmpty()) {
                            emitJS("window.__onVoiceFinal && window.__onVoiceFinal(" + JSONObject.quote(list.get(0)) + ");");
                        } else {
                            emitJS("window.__onVoiceState && window.__onVoiceState('idle', '');");
                        }
                    }
                    @Override
                    public void onPartialResults(Bundle partialResults) {
                        ArrayList<String> list = partialResults != null
                                ? partialResults.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION) : null;
                        if (list != null && !list.isEmpty()) {
                            emitJS("window.__onVoicePartial && window.__onVoicePartial(" + JSONObject.quote(list.get(0)) + ");");
                        }
                    }
                    @Override public void onEvent(int eventType, Bundle params) {}
                });
                recognizer.startListening(intent);
                return;
            } catch (Throwable t) {
                Log.w(TAG, "Direct SpeechRecognizer failed, using fallback intent", t);
            }
        }
        launchFallbackVoiceActivity(intent);
    }

    private void launchFallbackVoiceActivity(Intent intent) {
        try {
            listening = true;
            emitJS("window.__onVoiceState && window.__onVoiceState('listening', 'Слушаю...');");
            activity.startActivityForResult(intent, REQ_SPEECH_ACTIVITY);
        } catch (Throwable t) {
            listening = false;
            emitJS("window.__onVoiceState && window.__onVoiceState('error', 'Голосовой ввод недоступен на этом ТВ — используй телефон или клавиатуру');");
        }
    }

    public void destroy() {
        try { if (recognizer != null) recognizer.destroy(); } catch (Throwable ignored) {}
        try {
            if (tts != null) {
                tts.stop();
                tts.shutdown();
            }
        } catch (Throwable ignored) {}
    }

    private void emitJS(String script) {
        mainHandler.post(() -> {
            if (webView != null) {
                webView.evaluateJavascript(script, null);
            }
        });
    }

    private static String sanitizeForSpeech(String text) {
        String s = text;
        // Drop fenced code blocks from speech output
        s = s.replaceAll("(?s)```.*?```", " ");
        // Strip markdown formatting and URLs
        s = s.replaceAll("https?://\\S+", "");
        s = s.replaceAll("[`*_#>\\[\\]]+", " ");
        s = s.replaceAll("\\s+", " ").trim();
        if (s.length() > 450) {
            s = s.substring(0, 450);
        }
        return s;
    }
}
