package com.fridmak.maillens;

import android.Manifest;
import android.app.Activity;
import android.content.ActivityNotFoundException;
import android.content.ComponentName;
import android.content.Intent;
import android.content.ServiceConnection;
import android.content.pm.PackageManager;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.IBinder;
import android.view.View;
import android.view.ViewGroup;
import android.webkit.CookieManager;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.FrameLayout;
import android.widget.TextView;

import java.util.Collections;

import mobile.App;

/**
 * Hosts the MailLens web UI in a WebView.
 *
 * The Go server runs in a foreground service, so closing the activity keeps a
 * manual run and the background interval alive. The first load carries the
 * one-time token header; the server answers with an HttpOnly cookie, so later
 * requests need no token in a URL. Navigation stays inside the WebView only
 * for the app origin; every other http(s) link opens in the default handler,
 * with Gmail preferred for mail.google.com message links.
 */
public final class MainActivity extends Activity {
    private static final String TOKEN_HEADER = "X-Maillens-Token";
    private static final int NOTIFICATION_PERMISSION = 1;

    private WebView webView;
    private String appOrigin;
    private MailLensService service;
    private boolean bound;
    private volatile boolean destroyed;

    private final ServiceConnection connection = new ServiceConnection() {
        @Override
        public void onServiceConnected(ComponentName name, IBinder binder) {
            MailLensService started = ((MailLensService.LocalBinder) binder).service();
            service = started;
            started.setListener(new MailLensService.Listener() {
                @Override
                public void onReady(App ready) {
                    runOnUiThread(() -> attach(ready));
                }

                @Override
                public void onFailed(Exception error) {
                    runOnUiThread(() -> showFailure(error));
                }
            });
        }

        @Override
        public void onServiceDisconnected(ComponentName name) {
            service = null;
        }
    };

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        showMessage("Запуск MailLens…");
        requestNotificationPermission();
        startForegroundService(new Intent(this, MailLensService.class));
    }

    @Override
    protected void onStart() {
        super.onStart();
        if (!bound) {
            bound = bindService(new Intent(this, MailLensService.class), connection, BIND_AUTO_CREATE);
            if (!bound) {
                showFailure(new IllegalStateException("Не удалось подключиться к службе MailLens."));
            }
        }
    }

    /** Asks for the Android 13 notification permission when needed. */
    private void requestNotificationPermission() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) {
            return;
        }
        if (checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED) {
            return;
        }
        requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, NOTIFICATION_PERMISSION);
    }

    /** Installs the WebView after the server is listening. */
    private void attach(App started) {
        if (destroyed || webView != null) {
            return;
        }
        Uri parsed = Uri.parse(started.url());
        appOrigin = parsed.getScheme() + "://" + parsed.getAuthority();

        webView = new WebView(this);
        webView.setLayoutParams(new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        configure(webView);
        setContentView(webView);
        webView.loadUrl(started.url(), Collections.singletonMap(TOKEN_HEADER, started.token()));
    }

    /** Applies the security and rendering settings of the embedded browser. */
    private void configure(WebView view) {
        WebSettings settings = view.getSettings();
        settings.setJavaScriptEnabled(true);
        settings.setDomStorageEnabled(true);
        settings.setAllowFileAccess(false);
        settings.setAllowContentAccess(false);
        settings.setAllowFileAccessFromFileURLs(false);
        settings.setAllowUniversalAccessFromFileURLs(false);
        settings.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        settings.setSupportMultipleWindows(false);
        settings.setJavaScriptCanOpenWindowsAutomatically(false);
        settings.setSupportZoom(false);
        settings.setBuiltInZoomControls(false);
        settings.setDisplayZoomControls(false);
        settings.setGeolocationEnabled(false);
        settings.setDatabaseEnabled(false);

        CookieManager cookies = CookieManager.getInstance();
        cookies.setAcceptCookie(true);
        cookies.setAcceptThirdPartyCookies(view, false);

        view.setBackgroundColor(getColor(R.color.page_background));
        view.setWebViewClient(new WebViewClient() {
            @Override
            public boolean shouldOverrideUrlLoading(WebView browser, WebResourceRequest request) {
                return route(request.getUrl());
            }

            @Override
            public boolean shouldOverrideUrlLoading(WebView browser, String url) {
                return route(Uri.parse(url));
            }
        });
    }

    /**
     * Keeps the app origin inside the WebView and sends every other link to the
     * system browser. Unknown schemes such as file:, intent: and javascript:
     * are blocked.
     */
    private boolean route(Uri uri) {
        String scheme = uri.getScheme() == null ? "" : uri.getScheme().toLowerCase();
        if (!scheme.equals("http") && !scheme.equals("https")) {
            return true;
        }
        String origin = scheme + "://" + uri.getAuthority();
        if (origin.equals(appOrigin)) {
            return false;
        }
        openExternal(uri);
        return true;
    }

    /**
     * Opens a link outside the WebView, preferring the Gmail app for Gmail
     * messages and falling back to the default handler.
     */
    private void openExternal(Uri uri) {
        if ("mail.google.com".equalsIgnoreCase(uri.getHost())) {
            Intent gmail = new Intent(Intent.ACTION_VIEW, uri).setPackage("com.google.android.gm");
            try {
                startActivity(gmail);
                return;
            } catch (ActivityNotFoundException ignored) {
                // Gmail is not installed; the default handler still works.
            }
        }
        try {
            startActivity(new Intent(Intent.ACTION_VIEW, uri));
        } catch (ActivityNotFoundException ignored) {
            // A device without a browser keeps the page as it is.
        }
    }

    /** Shows a readable startup error instead of a blank screen. */
    private void showFailure(Exception error) {
        String message = error.getMessage();
        if (message == null || message.trim().isEmpty()) {
            message = error.getClass().getSimpleName();
        }
        showMessage("MailLens не запустился:\n\n" + message);
    }

    /** Replaces the content with a centered text message. */
    private void showMessage(String text) {
        TextView view = new TextView(this);
        int padding = Math.round(24 * getResources().getDisplayMetrics().density);
        view.setPadding(padding, padding, padding, padding);
        view.setTextSize(15);
        view.setText(text);
        setContentView(view);
    }

    @Override
    protected void onPause() {
        if (webView != null) {
            webView.onPause();
        }
        super.onPause();
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (webView != null) {
            webView.onResume();
        }
    }

    @Override
    @SuppressWarnings("deprecation")
    public void onBackPressed() {
        if (webView != null && webView.canGoBack()) {
            webView.goBack();
            return;
        }
        super.onBackPressed();
    }

    @Override
    protected void onStop() {
        if (service != null) {
            service.setListener(null);
            service = null;
        }
        if (bound) {
            unbindService(connection);
            bound = false;
        }
        super.onStop();
    }

    @Override
    protected void onDestroy() {
        destroyed = true;
        if (webView != null) {
            webView.stopLoading();
            webView.loadUrl("about:blank");
            webView.destroy();
            webView = null;
        }
        super.onDestroy();
    }
}
