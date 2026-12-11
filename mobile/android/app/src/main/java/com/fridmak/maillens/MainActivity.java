package com.fridmak.maillens;

import android.Manifest;
import android.app.Activity;
import android.app.AlertDialog;
import android.content.ActivityNotFoundException;
import android.content.ComponentName;
import android.content.Intent;
import android.content.ServiceConnection;
import android.content.pm.PackageManager;
import android.content.res.Configuration;
import android.graphics.Color;
import android.content.pm.ResolveInfo;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.IBinder;
import android.provider.Settings;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.Window;
import android.view.WindowInsetsController;
import android.webkit.CookieManager;
import android.webkit.JavascriptInterface;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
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
    private String appToken;
    private String currentUrl;
    private String pendingUrl;
    private MailLensService service;
    private boolean bound;
    private boolean active;
    private volatile boolean destroyed;

    private final ServiceConnection connection = new ServiceConnection() {
        @Override
        public void onServiceConnected(ComponentName name, IBinder binder) {
            if (destroyed || isFinishing() || !active) {
                return;
            }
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

                @Override
                public void onStopped() {
                    runOnUiThread(MainActivity.this::showStopped);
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
        // showMessage installs the content view first: the decor view (and
        // its insets controller) does not exist before setContentView.
        showMessage("Запуск MailLens…");
        applySystemBars(isNightMode());
        requestNotificationPermission();
        rememberIntent(getIntent());
    }

    @Override
    protected void onStart() {
        super.onStart();
        active = true;
        Intent intent = new Intent(this, MailLensService.class);
        try {
            startForegroundService(intent);
        } catch (RuntimeException error) {
            showFailure(new IllegalStateException(getString(R.string.error_foreground_blocked)));
            return;
        }
        if (!bound) {
            bound = bindService(intent, connection, BIND_AUTO_CREATE);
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

    @Override
    public void onRequestPermissionsResult(int requestCode, String[] permissions, int[] grantResults) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults);
        if (requestCode != NOTIFICATION_PERMISSION || destroyed || isFinishing()) {
            return;
        }
        boolean granted = grantResults.length > 0 && grantResults[0] == PackageManager.PERMISSION_GRANTED;
        if (granted) {
            return;
        }
        // Without the permission the ongoing notification cannot be shown, so
        // the user must learn where to enable it instead of losing the
        // background indicator silently.
        new AlertDialog.Builder(this)
                .setTitle(R.string.permission_notifications_title)
                .setMessage(R.string.permission_notifications_message)
                .setPositiveButton(R.string.permission_open_settings, (dialog, which) -> openNotificationSettings())
                .setNegativeButton(R.string.permission_not_now, null)
                .show();
    }

    /** Opens this app's notification settings screen. */
    private void openNotificationSettings() {
        Intent intent = new Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                .putExtra(Settings.EXTRA_APP_PACKAGE, getPackageName());
        try {
            startActivity(intent);
        } catch (ActivityNotFoundException ignored) {
            try {
                startActivity(new Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS)
                        .setData(Uri.parse("package:" + getPackageName())));
            } catch (ActivityNotFoundException ignoredToo) {
                // No settings screen exists on this device; nothing to open.
            }
        }
    }

    /** Installs or reloads the WebView after the server is listening. */
    private void attach(App started) {
        if (destroyed) {
            return;
        }
        String target = started.url();
        if (pendingUrl != null && sameOrigin(pendingUrl, started.url())) {
            target = pendingUrl;
        }
        pendingUrl = null;
        if (webView != null) {
            if (!target.equals(currentUrl)) {
                currentUrl = target;
                appOrigin = origin(started.url());
                appToken = started.token();
                webView.loadUrl(target, Collections.singletonMap(TOKEN_HEADER, appToken));
            }
            return;
        }
        appOrigin = origin(started.url());
        currentUrl = target;
        appToken = started.token();

        webView = new WebView(this);
        webView.setLayoutParams(new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        configure(webView);
        setContentView(webView);
        webView.loadUrl(target, Collections.singletonMap(TOKEN_HEADER, appToken));
    }

    /** Remembers a local digest URL carried by a notification. */
    private void rememberIntent(Intent intent) {
        if (intent == null || intent.getData() == null || !isLocalUri(intent.getData())) {
            return;
        }
        String target = intent.getData().toString();
        // A notification may outlive a service restart on a new loopback port.
        // Ignore it instead of loading a dead address into a live WebView.
        if (webView != null && appOrigin != null && !sameOrigin(target, appOrigin)) {
            return;
        }
        pendingUrl = target;
        if (webView != null && appToken != null) {
            String next = pendingUrl;
            pendingUrl = null;
            webView.loadUrl(next, Collections.singletonMap(TOKEN_HEADER, appToken));
        }
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        setIntent(intent);
        rememberIntent(intent);
    }

    /** Returns true for loopback HTTP URLs only. */
    private static boolean isLocalUri(Uri uri) {
        String scheme = uri.getScheme() == null ? "" : uri.getScheme().toLowerCase();
        if (!scheme.equals("http")) {
            return false;
        }
        String host = uri.getHost() == null ? "" : uri.getHost().toLowerCase();
        return host.equals("127.0.0.1") || host.equals("localhost") || host.equals("::1");
    }

    /** Returns the origin of an absolute URL. */
    private static String origin(String raw) {
        Uri uri = Uri.parse(raw);
        return uri.getScheme() + "://" + uri.getAuthority();
    }

    /** Compares the origins of two absolute URLs. */
    private static boolean sameOrigin(String left, String right) {
        return origin(left).equalsIgnoreCase(origin(right));
    }

    /** Reports whether the system is currently in night mode. */
    private boolean isNightMode() {
        return (getResources().getConfiguration().uiMode & Configuration.UI_MODE_NIGHT_MASK)
                == Configuration.UI_MODE_NIGHT_YES;
    }

    /** Colors the system bars after the page theme so the chrome never clashes with the page. */
    private void applySystemBars(boolean dark) {
        Window window = getWindow();
        if (window == null) {
            return;
        }
        int bar = Color.parseColor(dark ? "#0A0A0A" : "#FFFFFF");
        window.setStatusBarColor(bar);
        window.setNavigationBarColor(bar);
        int lightBars = WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS
                | WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS;
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                WindowInsetsController controller = window.getInsetsController();
                if (controller != null) {
                    controller.setSystemBarsAppearance(dark ? 0 : lightBars, lightBars);
                }
            } else {
                View decor = window.getDecorView();
                int flags = View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR
                        | View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR;
                decor.setSystemUiVisibility(dark
                        ? decor.getSystemUiVisibility() & ~flags
                        : decor.getSystemUiVisibility() | flags);
            }
        } catch (RuntimeException ignored) {
            // Bar coloring is cosmetic; never let it take the activity down
            // (getInsetsController can NPE before the decor view exists).
        }
    }

    /** Page-side theme bridge: the web theme drives the native system bars. */
    private final class ThemeBridge {
        @JavascriptInterface
        public void setDarkMode(boolean dark) {
            runOnUiThread(() -> {
                applySystemBars(dark);
                if (webView != null) {
                    webView.setBackgroundColor(Color.parseColor(dark ? "#0A0A0A" : "#FFFFFF"));
                }
            });
        }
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
        // Pinch zoom stays available for low-vision users; the page itself
        // already lifts form fields to 16px so focus does not trigger it.
        settings.setSupportZoom(true);
        settings.setBuiltInZoomControls(true);
        settings.setDisplayZoomControls(false);
        settings.setGeolocationEnabled(false);
        settings.setDatabaseEnabled(false);
        view.addJavascriptInterface(new ThemeBridge(), "MailLensTheme");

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

            @Override
            public void onReceivedError(WebView view, WebResourceRequest request, WebResourceError error) {
                if (request.isForMainFrame()) {
                    runOnUiThread(() -> showMessage(getString(R.string.status_server_lost), true));
                }
            }

            @Override
            public boolean onRenderProcessGone(WebView view, android.webkit.RenderProcessGoneDetail detail) {
                runOnUiThread(() -> showMessage(getString(R.string.status_server_lost), true));
                return true;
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
     * Opens a link outside the WebView.
     *
     * Gmail message links go to the default browser instead of the Gmail app
     * only. Handing mail.google.com to Gmail launches its message activity
     * directly, and on devices where that activity is missing from the dex
     * the Gmail process dies with ClassNotFoundException. A browser always
     * opens the same message page, so the click never ends in a crash dialog.
     */
    private void openExternal(Uri uri) {
        Intent view = new Intent(Intent.ACTION_VIEW, uri);
        if ("mail.google.com".equalsIgnoreCase(uri.getHost())) {
            String browser = defaultBrowser();
            if (browser != null) {
                view.setPackage(browser);
            }
        }
        try {
            startActivity(view);
            return;
        } catch (ActivityNotFoundException ignored) {
            // The chosen handler disappeared; the plain intent still works.
        }
        try {
            startActivity(new Intent(Intent.ACTION_VIEW, uri));
        } catch (ActivityNotFoundException ignored) {
            // A device without a browser keeps the page as it is.
        }
    }

    /** Returns the package that opens ordinary web links, or null when none. */
    private String defaultBrowser() {
        Intent probe = new Intent(Intent.ACTION_VIEW, Uri.parse("https://example.com/"));
        ResolveInfo resolved = getPackageManager()
                .resolveActivity(probe, PackageManager.MATCH_DEFAULT_ONLY);
        if (resolved == null || resolved.activityInfo == null) {
            return null;
        }
        String name = resolved.activityInfo.packageName;
        if (name == null || name.equals(getPackageName()) || name.equals("com.google.android.gm")) {
            return null;
        }
        return name;
    }

    /** Shows a readable startup error instead of a blank screen. */
    private void showFailure(Exception error) {
        if (destroyed || isFinishing()) {
            return;
        }
        String message = error.getMessage();
        if (message == null || message.trim().isEmpty()) {
            message = error.getClass().getSimpleName();
        }
        showMessage("MailLens не запустился:\n\n" + message, true);
    }

    /** Shows the stopped state with a way to start the server again. */
    private void showStopped() {
        if (destroyed || isFinishing()) {
            return;
        }
        showMessage(getString(R.string.status_stopped), true);
    }

    /** Starts the foreground service again from the stopped or failed screen. */
    private void restartServer() {
        if (destroyed || isFinishing()) {
            return;
        }
        showMessage("Запуск MailLens…");
        startForegroundService(new Intent(this, MailLensService.class));
    }

    /** Replaces the content with a centered text message. */
    private void showMessage(String text) {
        showMessage(text, false);
    }

    /**
     * Replaces the content with a message and, when requested, a start button.
     *
     * The previous WebView belongs to a server that is no longer running, so
     * it is released before the message appears; a later restart creates a
     * fresh WebView for the new loopback address and token.
     */
    private void showMessage(String text, boolean offerStart) {
        if (destroyed || isFinishing()) {
            return;
        }
        releaseWebView();
        float density = getResources().getDisplayMetrics().density;
        int padding = Math.round(24 * density);
        LinearLayout layout = new LinearLayout(this);
        layout.setOrientation(LinearLayout.VERTICAL);
        layout.setGravity(Gravity.CENTER);
        TextView view = new TextView(this);
        view.setPadding(padding, padding, padding, padding);
        view.setGravity(Gravity.CENTER);
        view.setTextSize(15);
        view.setText(text);
        layout.addView(view);
        if (offerStart) {
            Button start = new Button(this);
            start.setText(R.string.action_start);
            start.setOnClickListener(ignored -> restartServer());
            LinearLayout.LayoutParams params = new LinearLayout.LayoutParams(
                    Math.round(200 * density), Math.round(48 * density));
            params.topMargin = Math.round(16 * density);
            params.gravity = Gravity.CENTER_HORIZONTAL;
            start.setLayoutParams(params);
            layout.addView(start);
        }
        setContentView(layout);
    }

    /** Destroys the embedded browser and forgets the previous server address. */
    private void releaseWebView() {
        if (webView == null) {
            return;
        }
        webView.stopLoading();
        webView.loadUrl("about:blank");
        webView.destroy();
        webView = null;
        currentUrl = null;
        appOrigin = null;
        appToken = null;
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
        active = false;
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
        releaseWebView();
        super.onDestroy();
    }
}
