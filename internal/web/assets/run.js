(function () {
  'use strict';

  var root = document.querySelector('[data-run]');
  if (!root) return;

  var button = root.querySelector('[data-run-start]');
  var openLink = root.querySelector('[data-run-open]');
  var hint = root.querySelector('[data-run-hint]');
  var status = root.querySelector('[data-run-status]');
  var live = root.querySelector('[data-run-live]');
  var progress = root.querySelector('[data-run-progress]');
  var bar = root.querySelector('[data-run-bar]');

  var POLL_MS = 2500;
  var START_TIMEOUT_MS = 15000;
  var SLOW_MS = 120000;
  var COOLDOWN_FALLBACK_S = 60;

  var state = {
    generated: '',
    revision: 0,
    running: false,
    complete: true,
    scanned: 0,
    target: 0,
    pending: 0,
    items: 0,
    note: ''
  };
  var pollTimer = null;
  var cooldownTimer = null;
  var cooldownLeft = 0;
  var runStartedAt = 0;
  var slowAnnounced = false;
  var starting = false;
  var ready = false;
  var kind = 'loading';
  var initialCheckPromise = null;

  function text(element, value) {
    if (element && element.textContent !== value) element.textContent = value;
  }

  function announce(message) {
    if (!ready || !live) return;
    live.textContent = '';
    window.setTimeout(function () { live.textContent = message; }, 20);
  }

  function plural(count, one, few, many) {
    var last = count % 10;
    var lastTwo = count % 100;
    if (last === 1 && lastTwo !== 11) return one;
    if (last >= 2 && last <= 4 && (lastTwo < 10 || lastTwo >= 20)) return few;
    return many;
  }

  function formatMoment(value) {
    if (!value) return '';
    var date = new Date(value);
    if (isNaN(date.getTime())) return String(value);
    try {
      return new Intl.DateTimeFormat('ru-RU', {
        day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit'
      }).format(date);
    } catch (error) {
      return date.toLocaleString('ru-RU');
    }
  }

  function buttonLabel() {
    if (state.pending > 0) return 'Собрать ещё';
    return state.generated ? 'Пересобрать дайджест' : 'Собрать дайджест';
  }

  function setButton(disabled, label) {
    if (!button) return;
    button.disabled = disabled;
    button.setAttribute('aria-busy', disabled ? 'true' : 'false');
    text(button, disabled ? (label || 'Идёт сбор...') : buttonLabel());
  }

  function setOpen(visible) {
    if (openLink) openLink.hidden = !visible;
  }

  function setProgress(mode, scanned, target) {
    if (!progress) return;
    progress.hidden = mode === 'hidden';
    progress.classList.toggle('is-indeterminate', mode === 'indeterminate');
    if (mode === 'hidden') return;
    if (mode === 'indeterminate') {
      progress.removeAttribute('aria-valuenow');
      progress.setAttribute('aria-valuetext', 'Ожидание запуска');
      if (bar) bar.style.width = '';
      return;
    }
    var total = target > 0 ? target : 0;
    var done = Math.min(scanned > 0 ? scanned : 0, total);
    progress.setAttribute('aria-valuemax', String(total));
    progress.setAttribute('aria-valuenow', String(done));
    progress.setAttribute('aria-valuetext', 'Обработано ' + done + ' из ' + total);
    if (bar) bar.style.width = (total ? Math.round(done / total * 100) : 0) + '%';
  }

  function lastRunText() {
    return state.generated ? 'Последний сбор: ' + formatMoment(state.generated) : '';
  }

  function renderFirst() {
    kind = 'first';
    text(hint, 'Соберём письма за последние дни и покажем, что стоит прочитать.');
    text(status, 'Первый сбор ещё не запускался.');
    setButton(false);
    setOpen(false);
    setProgress('hidden');
  }

  function pendingNote() {
    if (state.pending <= 0) return '';
    return ' Ещё ' + state.pending + ' ' +
      plural(state.pending, 'письмо ждёт', 'письма ждут', 'писем ждут') + ' следующего запуска.';
  }

  function renderIdle() {
    kind = 'idle';
    text(hint, 'Дайджест готов. Можно собрать свежий.' + pendingNote());
    text(status, lastRunText());
    setButton(false);
    setOpen(false);
    setProgress('hidden');
  }

  function renderEmpty() {
    kind = 'empty';
    var message = state.pending > 0 ? 'Дайджест пуст.' : (state.note || 'Новых писем нет.');
    text(hint, message + pendingNote());
    text(status, lastRunText());
    setButton(false);
    setOpen(false);
    setProgress('hidden');
  }

  function renderStarting() {
    kind = 'starting';
    text(hint, 'Запускаю сбор.');
    text(status, 'Ждём подтверждения от сервера.');
    setButton(true, 'Запускаю...');
    setOpen(false);
    setProgress('indeterminate');
  }

  function renderRunning() {
    kind = 'running';
    if (!runStartedAt) runStartedAt = Date.now();
    var slow = Date.now() - runStartedAt > SLOW_MS;
    var message;
    if (state.target > 0) {
      message = 'Обработано ' + state.scanned + ' из ' + state.target + ' найденных.';
      if (state.pending > 0 && state.scanned >= state.target) {
        message += ' Ещё ' + state.pending + ' ' +
          plural(state.pending, 'письмо ждёт', 'письма ждут', 'писем ждут') + ' следующего запуска.';
      }
    } else {
      message = 'Ищу непрочитанные письма.';
    }
    if (slow) {
      message += ' Сбор идёт больше двух минут.';
      if (!slowAnnounced) {
        slowAnnounced = true;
        announce('Сбор идёт больше двух минут.');
      }
    }
    text(status, message);
    setButton(true, 'Идёт сбор...');
    setOpen(false);
    setProgress(state.target > 0 ? 'determinate' : 'indeterminate', state.scanned, state.target);
  }

  function renderSuccess(emptyResult) {
    kind = 'success';
    var message = emptyResult
      ? (state.pending > 0 ? 'Дайджест пуст.' : (state.note || 'Новых писем нет.'))
      : 'Дайджест обновлён.';
    text(hint, message + pendingNote());
    text(status, lastRunText());
    setButton(false);
    setOpen(true);
    setProgress('hidden');
    announce(emptyResult ? 'Сбор завершён, новых писем нет.' : 'Дайджест готов.');
    document.dispatchEvent(new CustomEvent('maillens:run-complete'));
  }

  function renderInterrupted() {
    kind = 'interrupted';
    text(hint, 'Сбор прервался. Дайджест может быть неполным.');
    text(status, state.generated
      ? lastRunText() + '. Запусти сбор ещё раз.'
      : 'Данных о последнем сборе нет. Запусти сбор ещё раз.');
    setButton(false);
    setOpen(state.items > 0);
    setProgress('hidden');
    announce('Сбор прервался. Дайджест может быть неполным.');
  }

  function renderSaved() {
    kind = 'saved';
    text(hint, 'Настройки сохранены.');
    text(status, 'Сохранено.');
    setButton(false);
    setOpen(false);
    setProgress('hidden');
    announce('Сохранено.');
  }

  function renderStartError(detail) {
    kind = 'start-error';
    text(hint, 'Не удалось запустить сбор.');
    text(status, detail || 'Сервер отклонил запуск. Попробуй ещё раз.');
    setButton(false);
    setOpen(false);
    setProgress('hidden');
    announce('Не удалось запустить сбор.');
  }

  function renderStartUnknown() {
    kind = 'start-unknown';
    text(hint, 'Запуск принят.');
    text(status, 'Сервер не сообщает о ходе сбора. Проверь дайджест позже.');
    setButton(false);
    setOpen(false);
    setProgress('hidden');
    announce('Запуск принят, но сервер не сообщает о ходе сбора.');
  }

  function renderNetworkError() {
    kind = 'network-error';
    text(hint, 'Сервер не ответил.');
    text(status, 'Проверь, что maillens запущен, и попробуй ещё раз.');
    setButton(false);
    setOpen(false);
    setProgress('hidden');
    announce('Сервер не ответил.');
  }

  function renderCooldown() {
    kind = 'cooldown';
    text(hint, 'Пауза между запусками.');
    text(status, 'Повторить можно через ' + cooldownLeft + ' ' +
      plural(cooldownLeft, 'секунду', 'секунды', 'секунд') + '.');
    setButton(true, 'Повторить через ' + cooldownLeft + ' с');
    setOpen(false);
    setProgress('hidden');
  }

  function stopPolling() {
    if (pollTimer !== null) {
      window.clearInterval(pollTimer);
      pollTimer = null;
    }
  }

  function startPolling() {
    if (pollTimer !== null || document.hidden) return;
    pollTimer = window.setInterval(pollOnce, POLL_MS);
  }

  function capture(payload) {
    state.generated = String(payload.generated || '');
    state.revision = Number(payload.revision) || 0;
    state.running = payload.running === true;
    state.complete = payload.complete !== false;
    state.scanned = Number(payload.scanned) || 0;
    state.target = Number(payload.target) || 0;
    state.pending = Number(payload.pending) || 0;
    state.items = Array.isArray(payload.items) ? payload.items.length : (Number(payload.total) || 0);
    state.note = typeof payload.note === 'string' ? payload.note : '';
  }

  function dispatchDigest(payload) {
    document.dispatchEvent(new CustomEvent('maillens:digest', { detail: payload }));
  }

  async function getDigest() {
    var response = await fetch('/api/digest', { cache: 'no-store' });
    if (!response.ok) throw new Error('status ' + response.status);
    return response.json();
  }

  function applySnapshot(payload) {
    var wasRunning = state.running;
    capture(payload);

    if (state.running) {
      if (!wasRunning) {
        runStartedAt = Date.now();
        slowAnnounced = false;
        announce('Идёт сбор дайджеста.');
      }
      renderRunning();
      startPolling();
      return;
    }

    stopPolling();

    if (wasRunning) {
      runStartedAt = 0;
      if (!state.complete) {
        renderInterrupted();
      } else if (state.items === 0) {
        renderSuccess(true);
      } else {
        renderSuccess(false);
      }
      return;
    }

    if (!state.generated) {
      renderFirst();
    } else if (!state.complete) {
      renderInterrupted();
    } else if (state.items === 0) {
      renderEmpty();
    } else {
      renderIdle();
    }
  }

  async function pollOnce() {
    try {
      var payload = await getDigest();
      dispatchDigest(payload);
      applySnapshot(payload);
    } catch (error) {
      stopPolling();
      if (!document.hidden) renderNetworkError();
    }
  }

  async function initialCheck() {
    try {
      var payload = await getDigest();
      dispatchDigest(payload);
      applySnapshot(payload);
    } catch (error) {
      renderNetworkError();
    }
    ready = true;
  }

  function startCooldown(seconds) {
    stopPolling();
    cooldownLeft = Math.max(1, Math.ceil(seconds || COOLDOWN_FALLBACK_S));
    renderCooldown();
    announce('Пауза между запусками: ' + cooldownLeft + ' ' +
      plural(cooldownLeft, 'секунда', 'секунды', 'секунд') + '.');
    if (cooldownTimer !== null) window.clearInterval(cooldownTimer);
    cooldownTimer = window.setInterval(function () {
      cooldownLeft -= 1;
      if (cooldownLeft <= 0) {
        window.clearInterval(cooldownTimer);
        cooldownTimer = null;
        if (!state.generated) {
          renderFirst();
        } else if (!state.complete) {
          renderInterrupted();
        } else if (state.items === 0) {
          renderEmpty();
        } else {
          renderIdle();
        }
        text(status, 'Можно запускать сбор.');
        return;
      }
      renderCooldown();
    }, 1000);
  }

  function wait(milliseconds) {
    return new Promise(function (resolve) { window.setTimeout(resolve, milliseconds); });
  }

  async function waitForRunning() {
    var deadline = Date.now() + START_TIMEOUT_MS;
    var before = { generated: state.generated, revision: state.revision };
    while (Date.now() < deadline) {
      await wait(800);
      if (document.hidden) {
        text(status, 'Запуск принят. Проверка продолжится, когда страница снова станет активной.');
        setButton(true);
        setProgress('indeterminate');
        return;
      }
      var payload;
      try {
        payload = await getDigest();
      } catch (error) {
        renderNetworkError();
        return;
      }
      dispatchDigest(payload);
      capture(payload);
      if (state.running) {
        runStartedAt = Date.now();
        slowAnnounced = false;
        renderRunning();
        startPolling();
        return;
      }
      if (state.generated !== before.generated || state.revision !== before.revision) {
        renderSuccess(state.items === 0);
        return;
      }
    }
    renderStartUnknown();
  }

  async function start() {
    if (starting || kind === 'running' || kind === 'cooldown') return;
    // The button is disabled in these states, but a keyboard or an old page
    // could still post a second start request.
    if (button && button.disabled) return;
    starting = true;
    runStartedAt = 0;
    slowAnnounced = false;
    renderStarting();
    try {
      var response = await fetch('/api/refresh', { method: 'POST' });
      var data = {};
      try { data = await response.json(); } catch (error) { data = {}; }
      if (response.status === 202) {
        starting = false;
        await waitForRunning();
        return;
      }
      starting = false;
      if (response.status === 409) {
        runStartedAt = Date.now();
        renderRunning();
        startPolling();
        return;
      }
      if (response.status === 429) {
        startCooldown(Number(data.retry_after) || COOLDOWN_FALLBACK_S);
        return;
      }
      renderStartError(typeof data.detail === 'string' ? data.detail : '');
    } catch (error) {
      starting = false;
      renderNetworkError();
    }
  }

  // sync checks the automatic run started by a settings save. Four quick
  // polls catch the lock; a save refused by the interval shows "Сохранено"
  // instead of promising a run that never starts.
  async function sync() {
    if (initialCheckPromise) {
      await initialCheckPromise;
      initialCheckPromise = null;
    }
    if (starting || kind === 'starting' || state.running || cooldownTimer !== null) return false;
    var before = { generated: state.generated, revision: state.revision };
    var delays = [600, 900, 1200, 1500];
    for (var i = 0; i < delays.length; i += 1) {
      await wait(delays[i]);
      var payload;
      try {
        payload = await getDigest();
      } catch (error) {
        break;
      }
      dispatchDigest(payload);
      capture(payload);
      if (state.running) {
        runStartedAt = Date.now();
        slowAnnounced = false;
        renderRunning();
        startPolling();
        return true;
      }
      if (state.generated !== before.generated || state.revision !== before.revision) {
        renderSuccess(state.items === 0);
        return true;
      }
      if (!state.complete && state.generated) {
        renderInterrupted();
        return true;
      }
    }
    renderSaved();
    return false;
  }

  if (button) {
    button.addEventListener('click', function (event) {
      event.preventDefault();
      start();
    });
  }

  document.addEventListener('visibilitychange', function () {
    if (document.hidden) {
      stopPolling();
      return;
    }
    if (cooldownTimer === null) pollOnce();
    if (state.running) startPolling();
  });

  window.MailLensRun = {
    start: start,
    sync: sync,
    state: function () { return kind; }
  };

  initialCheckPromise = initialCheck();
})();

// Account switcher in the top bar: shown only when more than one mailbox is
// configured. Switching reloads the digest of the selected account.
(function () {
  var nav = document.querySelector('.topnav');
  if (!nav) return;
  fetch('/api/accounts').then(function (response) {
    return response.ok ? response.json() : null;
  }).then(function (data) {
    if (!data || !data.accounts || data.accounts.length < 2) return;
    var wrap = document.createElement('div');
    wrap.className = 'select-wrap account-switch';
    var select = document.createElement('select');
    select.setAttribute('aria-label', 'Почта');
    data.accounts.forEach(function (account) {
      var option = document.createElement('option');
      option.value = account.id;
      option.textContent = account.email;
      if (account.active) option.selected = true;
      select.appendChild(option);
    });
    select.addEventListener('change', function () {
      fetch('/api/account/select', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id: select.value })
      }).then(function () { window.location.href = '/'; });
    });
    wrap.appendChild(select);
    wrap.insertAdjacentHTML('beforeend', '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m6 9.5 6 6 6-6"></path></svg>');
    nav.parentNode.insertBefore(wrap, nav);
  }).catch(function () {});
})();

// A notification activates its mailbox in the server before this window is
// focused. The digest page reloads when the server reports a different active
// account; the settings page opens the digest of that account. The timer is a
// fallback for the case when the window already had focus and gets no focus
// event.
(function () {
  var renderedAccount = document.body ? (document.body.getAttribute('data-account') || '') : '';
  if (!renderedAccount) return;
  function syncAccount() {
    fetch('/api/accounts', { cache: 'no-store' }).then(function (response) {
      return response.ok ? response.json() : null;
    }).then(function (next) {
      if (!next || !next.active || next.active === renderedAccount) return;
      if (location.pathname === '/') {
        window.location.reload();
        return;
      }
      window.location.href = '/';
    }).catch(function () {});
  }
  window.addEventListener('focus', syncAccount);
  document.addEventListener('visibilitychange', function () {
    if (document.visibilityState === 'visible') syncAccount();
  });
  setInterval(function () {
    if (document.visibilityState === 'visible') syncAccount();
  }, 5000);
})();
