package com.fridmak.maillens;

import android.app.Activity;
import android.content.ActivityNotFoundException;
import android.content.Intent;
import android.net.Uri;
import android.os.Bundle;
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

import java.util.TimeZone;

import mobile.App;
import mobile.Mobile;

/**
 * Hosts the MailLens web UI in a WebView.
 *
 * The Go server runs inside the app process and listens on loopback only. The
 * first load carries the one-time token header; the server answers with an
 * HttpOnly cookie, so later requests need no token in a URL. Navigation stays
 * inside the WebView only for the app origin; every other http(s) link opens
 * in the system browser.
 */
public final class MainActivity extends Activity {
    private static final String TOKEN_HEADER = "X-Maillens-Token";

    private App app;
    private WebView webView;
    private String appOrigin;
    private volatile boolean destroyed;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        showMessage("Запуск MailLens…");
        startServer();
    }

    /** Starts the Go server off the UI thread and swaps in the WebView. */
    private void startServer() {
        new Thread(() -> {
            try {
                App started = Mobile.startAt(getFilesDir().getAbsolutePath(),
                        TimeZone.getDefault().getID(),
                        TimeZone.getDefault().getOffset(System.currentTimeMillis()) / 60000);
                runOnUiThread(() -> attach(started));
            } catch (Exception error) {
                runOnUiThread(() -> showFailure(error));
            }
        }, "maillens-start").start();
    }

    /** Installs the WebView after the server is listening. */
    private void attach(App started) {
        if (destroyed) {
            started.stop();
            return;
        }
        app = started;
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
        try {
            startActivity(new Intent(Intent.ACTION_VIEW, uri));
        } catch (ActivityNotFoundException ignored) {
            // A device without a browser keeps the page as it is.
        }
        return true;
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
    protected void onDestroy() {
        destroyed = true;
        if (webView != null) {
            webView.stopLoading();
            webView.loadUrl("about:blank");
            webView.destroy();
            webView = null;
        }
        if (app != null) {
            app.stop();
            app = null;
        }
        super.onDestroy();
    }
}
