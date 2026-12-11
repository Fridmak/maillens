/* MailLens — shared shell: theme, accounts, view switch, toast, scroll spy. */
(function () {
  'use strict';

  var root = document.documentElement;
  var THEME_KEY = 'mailLens.theme';
  var VIEW_KEY = 'mailLens.view';
  var THEME_COLORS = { dark: '#0a0a0a', light: '#ffffff' };
  var toastEl = document.getElementById('toast');
  var toastText = document.getElementById('toast-text');
  var toastTimer = null;

  /* ---------- Theme ---------- */

  function storedTheme() {
    try {
      return localStorage.getItem(THEME_KEY);
    } catch (error) {
      return null;
    }
  }

  function setTheme(theme) {
    var next = theme === 'light' ? 'light' : 'dark';
    root.setAttribute('data-theme', next);
    var meta = document.querySelector('meta[name="theme-color"]');
    if (meta) meta.setAttribute('content', THEME_COLORS[next]);
    var buttons = document.querySelectorAll('[data-theme-btn]');
    for (var i = 0; i < buttons.length; i += 1) {
      buttons[i].setAttribute(
        'aria-pressed',
        String(buttons[i].getAttribute('data-theme-btn') === next)
      );
    }
    try {
      localStorage.setItem(THEME_KEY, next);
    } catch (error) {
      /* storage is optional */
    }
    // The Android WebView mirrors the page theme in its system bars through
    // this bridge; everywhere else the call is simply absent.
    try {
      if (window.MailLensTheme && window.MailLensTheme.setDarkMode) {
        window.MailLensTheme.setDarkMode(next === 'dark');
      }
    } catch (error) {
      /* the bridge is optional */
    }
  }

  setTheme(storedTheme() || 'dark');

  document.addEventListener('click', function (event) {
    var target = event.target.closest('[data-theme-btn]');
    if (!target) return;
    setTheme(target.getAttribute('data-theme-btn'));
  });

  // The phone top bar carries one toggle instead of the two-button switch:
  // tapping it flips to the other theme.
  document.addEventListener('click', function (event) {
    var toggle = event.target.closest('[data-theme-toggle]');
    if (!toggle) return;
    setTheme(root.getAttribute('data-theme') === 'dark' ? 'light' : 'dark');
  });

  /* ---------- Toast ---------- */

  function showToast(message, isError) {
    if (!toastEl || !toastText) return;
    toastEl.dataset.state = isError ? 'error' : '';
    toastText.textContent = message;
    toastEl.classList.add('is-on');
    if (toastTimer) window.clearTimeout(toastTimer);
    toastTimer = window.setTimeout(function () {
      toastEl.classList.remove('is-on');
    }, 3200);
  }

  document.addEventListener('click', function (event) {
    var target = event.target.closest('[data-toast]');
    if (!target) return;
    showToast(target.getAttribute('data-toast'));
  });

  window.MailLensToast = showToast;

  /* ---------- Digest: list / grid view ---------- */

  var viewToggle = document.getElementById('view-toggle');

  function setView(view) {
    var next = view === 'grid' ? 'grid' : 'list';
    document.body.setAttribute('data-view', next);
    root.removeAttribute('data-view');
    var isGrid = next === 'grid';
    if (viewToggle) {
      viewToggle.setAttribute('aria-pressed', String(isGrid));
      viewToggle.setAttribute('aria-label', isGrid ? 'Показать списком' : 'Показать сеткой');
    }
    try {
      localStorage.setItem(VIEW_KEY, next);
    } catch (error) {
      /* storage is optional */
    }
  }

  // Grid is the default for a new device. An explicit list choice made with
  // the switch is still respected.
  var storedView = 'grid';
  try {
    var savedView = localStorage.getItem(VIEW_KEY);
    if (savedView === 'list' || savedView === 'grid') storedView = savedView;
  } catch (error) {
    storedView = 'grid';
  }
  setView(storedView);

  if (viewToggle) {
    viewToggle.addEventListener('click', function () {
      setView(document.body.getAttribute('data-view') === 'grid' ? 'list' : 'grid');
    });
  }

  // Close the mobile mailbox menu when the user taps outside it.
  document.addEventListener('click', function (event) {
    var menu = document.querySelector('.mobile-account');
    if (menu && menu.open && !menu.contains(event.target)) menu.open = false;
  });
  document.addEventListener('keydown', function (event) {
    if (event.key !== 'Escape') return;
    var menu = document.querySelector('.mobile-account');
    if (menu && menu.open) {
      menu.open = false;
      var summary = menu.querySelector('summary');
      if (summary) summary.focus();
    }
  });

  /* ---------- Sidebar accounts ---------- */

  var accountsBox = document.getElementById('side-accounts');
  var mobileAccountSlot = document.getElementById('mobile-account-slot');

  function initials(email) {
    var local = String(email || '').split('@')[0];
    return local.slice(0, 2).toLowerCase();
  }

  var iconChevron = '<svg width="10" height="10" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" aria-hidden="true"><path d="M6 9l6 6 6-6"></path></svg>';
  var iconPlus = '<svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true"><path d="M12 5v14M5 12h14"></path></svg>';
  var iconLock = '<svg width="10" height="10" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><rect x="4" y="10" width="16" height="11" rx="2"></rect><path d="M8 10V7a4 4 0 0 1 8 0v3"></path></svg>';

  // renderMobileAccount builds the mailbox switcher shown in the mobile top
  // bar. The sidebar is hidden below 900 px, so this is the only account
  // selector on a phone.
  function renderMobileAccount(accounts) {
    if (!mobileAccountSlot) return;
    var active = null;
    accounts.forEach(function (account) {
      if (account.active) active = account;
    });
    if (!active) return;
    var html = '<details class="mobile-account">' +
      '<summary aria-label="Выбрать почту: ' + escapeHTML(active.email) + '">' +
      '<span class="account-mono" aria-hidden="true">' + initials(active.email) + '</span>' +
      '<span class="mobile-account-mail" title="' + escapeHTML(active.email) + '">' + escapeHTML(active.email) + '</span>' +
      iconChevron +
      '</summary>' +
      '<div class="mobile-account-list" role="menu" aria-label="Почты">';
    accounts.forEach(function (account) {
      html += '<a class="mobile-account-item' + (account.active ? ' is-active' : '') + '"' +
        ' href="/open/' + encodeURIComponent(account.id || '') + '" role="menuitem"' +
        (account.active ? ' aria-current="true"' : '') + '>' +
        '<span class="account-mono" aria-hidden="true">' + initials(account.email) + '</span>' +
        '<span class="mobile-account-item-mail" title="' + escapeHTML(account.email) + '">' + escapeHTML(account.email) + '</span>' +
        '</a>';
    });
    html += '<a class="mobile-account-add" href="/settings#mail" role="menuitem">' + iconPlus + 'Добавить аккаунт</a>' +
      '</div></details>';
    mobileAccountSlot.innerHTML = html;
  }

  function renderAccounts(accounts) {
    if (!accountsBox) return;
    var html = '';
    accounts.forEach(function (account) {
      // The private note wins over «основной», exactly like the server
      // template, so a redraw never hides the privacy state of a mailbox.
      var note = account.private_mode
        ? iconLock + 'приватный режим'
        : (account.active ? 'основной' : 'нажмите, чтобы открыть');
      html += '<a class="account' + (account.active ? ' is-active' : '') + '"' +
        ' href="#" data-account-id="' + String(account.id || '').replace(/"/g, '&quot;') + '">' +
        '<span class="account-mono" aria-hidden="true">' + initials(account.email) + '</span>' +
        '<span class="account-body">' +
        '<span class="account-mail">' + escapeHTML(account.email) + '</span>' +
        '<span class="account-note">' + note + '</span>' +
        '</span></a>';
    });
    accountsBox.innerHTML = html;
  }

  function escapeHTML(value) {
    return String(value === null || value === undefined ? '' : value).replace(/[&<>"']/g, function (ch) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[ch];
    });
  }

  var needsAccounts = (accountsBox && accountsBox.getAttribute('data-rendered') !== '1') || mobileAccountSlot;
  if (needsAccounts) {
    fetch('/api/accounts', { cache: 'no-store' })
      .then(function (response) {
        return response.ok ? response.json() : null;
      })
      .then(function (data) {
        if (!data || !Array.isArray(data.accounts) || !data.accounts.length) return;
        renderAccounts(data.accounts);
        renderMobileAccount(data.accounts);
      })
      .catch(function () {
        /* the sidebar keeps the server-rendered list, if any */
      });
  }

  document.addEventListener('click', function (event) {
    var link = event.target.closest('[data-account-id]');
    if (!link) return;
    event.preventDefault();
    var id = link.getAttribute('data-account-id');
    if (!id) return;
    fetch('/api/account/select', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ id: id })
    })
      .then(function (response) {
        // The server rejects an unknown mailbox with a 4xx/5xx status. Keep
        // the page on its current account and report the failure instead of
        // reloading into an unchanged digest.
        if (!response.ok) throw new Error('status ' + response.status);
        window.location.href = '/';
      })
      .catch(function () {
        showToast('Не удалось переключить почту.', true);
      });
  });

  /* ---------- Settings: sidebar scroll spy ---------- */

  var sectionLinks = Array.prototype.slice.call(document.querySelectorAll('[data-section-link]'));
  var sections = Array.prototype.slice.call(document.querySelectorAll('.section[id]'));

  if (sectionLinks.length && sections.length) {
    var spy = function () {
      var line = window.scrollY + 140;
      var current = sections[0].id;
      sections.forEach(function (section) {
        if (section.offsetTop <= line) current = section.id;
      });
      /* The last section may never reach the reading line. */
      if (window.innerHeight + window.scrollY >= document.body.scrollHeight - 4) {
        current = sections[sections.length - 1].id;
      }
      sectionLinks.forEach(function (link) {
        if (link.getAttribute('data-section-link') === current) {
          link.setAttribute('aria-current', 'true');
        } else {
          link.removeAttribute('aria-current');
        }
      });
    };
    window.addEventListener('scroll', spy, { passive: true });
    window.addEventListener('resize', spy);
    spy();
  }

})();
