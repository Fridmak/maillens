/* MailLens — shared shell: theme, accounts, view switch, toast, scroll spy. */
(function () {
  'use strict';

  var root = document.documentElement;
  var THEME_KEY = 'mailLens.theme';
  var VIEW_KEY = 'mailLens.view';
  var THEME_COLORS = { dark: '#12150f', light: '#e8e5d9' };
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
  }

  setTheme(storedTheme() || 'dark');

  document.addEventListener('click', function (event) {
    var target = event.target.closest('[data-theme-btn]');
    if (!target) return;
    setTheme(target.getAttribute('data-theme-btn'));
  });

  /* ---------- Toast ---------- */

  function showToast(message) {
    if (!toastEl || !toastText) return;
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

  var storedView = 'list';
  try {
    if (localStorage.getItem(VIEW_KEY) === 'grid') storedView = 'grid';
  } catch (error) {
    storedView = 'list';
  }
  setView(storedView);

  if (viewToggle) {
    viewToggle.addEventListener('click', function () {
      setView(document.body.getAttribute('data-view') === 'grid' ? 'list' : 'grid');
    });
  }

  /* ---------- Sidebar accounts ---------- */

  var accountsBox = document.getElementById('side-accounts');

  function initials(email) {
    var local = String(email || '').split('@')[0];
    return local.slice(0, 2).toLowerCase();
  }

  function renderAccounts(accounts) {
    if (!accountsBox) return;
    var html = '';
    accounts.forEach(function (account) {
      var note = account.active ? 'основной' : 'нажмите, чтобы открыть';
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

  if (accountsBox && accountsBox.getAttribute('data-rendered') !== '1') {
    fetch('/api/accounts', { cache: 'no-store' })
      .then(function (response) {
        return response.ok ? response.json() : null;
      })
      .then(function (data) {
        if (!data || !Array.isArray(data.accounts) || !data.accounts.length) return;
        renderAccounts(data.accounts);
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
      .then(function () {
        window.location.href = '/';
      })
      .catch(function () {
        showToast('Не удалось переключить почту.');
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
