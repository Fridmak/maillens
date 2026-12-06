(function () {
  'use strict';

  var MONTHS_SHORT = ['янв', 'фев', 'мар', 'апр', 'мая', 'июн', 'июл', 'авг', 'сен', 'окт', 'ноя', 'дек'];
  var MONTHS_FULL = ['января', 'февраля', 'марта', 'апреля', 'мая', 'июня', 'июля', 'августа', 'сентября', 'октября', 'ноября', 'декабря'];
  var LEVELS = { high: 'Высокая', medium: 'Средняя', low: 'Низкая' };
  var ORDER = { high: 0, medium: 1, low: 2 };

  var ICONS = {
    gmail: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="3" y="5.5" width="18" height="13" rx="3"></rect><path d="m4.5 8 7.5 5 7.5-5"></path></svg>',
    check: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m5 12.6 4.4 4.4L19 7.4"></path></svg>',
    chevron: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m6 9.5 6 6 6-6"></path></svg>'
  };

  function pad2(value) { return value < 10 ? '0' + value : String(value); }
  function startOfDay(date) { return new Date(date.getFullYear(), date.getMonth(), date.getDate()); }
  function dayDiff(date) { return Math.round((startOfDay(new Date()) - startOfDay(date)) / 86400000); }
  function clock(date) { return pad2(date.getHours()) + ':' + pad2(date.getMinutes()); }

  function humanDate(date) {
    var diff = dayDiff(date);
    if (diff <= 0) return 'сегодня ' + clock(date);
    if (diff === 1) return 'вчера ' + clock(date);
    if (diff < 7) return date.getDate() + ' ' + MONTHS_SHORT[date.getMonth()];
    return pad2(date.getDate()) + '.' + pad2(date.getMonth() + 1) + '.' + date.getFullYear();
  }

  function dayLabel(date) {
    var diff = dayDiff(date);
    if (diff <= 0) return 'сегодня';
    if (diff === 1) return 'вчера';
    if (diff < 7) return date.getDate() + ' ' + MONTHS_SHORT[date.getMonth()];
    return pad2(date.getDate()) + '.' + pad2(date.getMonth() + 1) + '.' + date.getFullYear();
  }

  function fullDate(date) {
    return date.getDate() + ' ' + MONTHS_FULL[date.getMonth()] + ' ' + date.getFullYear() + ', ' + clock(date);
  }

  function plural(count, one, few, many) {
    var last = count % 10;
    var lastTwo = count % 100;
    if (last === 1 && lastTwo !== 11) return one;
    if (last >= 2 && last <= 4 && (lastTwo < 10 || lastTwo >= 20)) return few;
    return many;
  }

  function esc(value) {
    return String(value === null || value === undefined ? '' : value)
      .replace(/[&<>"']/g, function (ch) {
        return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[ch];
      });
  }

  function shorten(text, limit) {
    return text.length > limit ? text.slice(0, limit - 1).trim() + '…' : text;
  }

  // safeLink accepts only Gmail HTTPS links; anything else becomes a no-op.
  function safeLink(value) {
    try {
      var url = new URL(String(value || ''), location.origin);
      if (url.protocol === 'https:' && url.hostname === 'mail.google.com') {
        return url.href;
      }
    } catch (error) { /* invalid URL */ }
    return '#';
  }

  function cssEscape(value) {
    if (window.CSS && typeof CSS.escape === 'function') {
      return CSS.escape(String(value));
    }
    return String(value).replace(/["\\\]\[]/g, '\\$&');
  }

  function parseFrom(raw) {
    var match = /^\s*"?([^"<]*?)"?\s*<([^>]+)>\s*$/.exec(String(raw || ''));
    if (match) {
      var name = match[1].trim();
      return { name: name || match[2].split('@')[0], email: match[2].trim() };
    }
    return { name: String(raw || '').trim(), email: '' };
  }

  function levelOf(value) {
    if (value === 'высокая') return 'high';
    if (value === 'средняя') return 'medium';
    return 'low';
  }

  function toDate(value) {
    var date = new Date(value);
    return isNaN(date.getTime()) ? new Date(0) : date;
  }

  function mapItem(item) {
    return {
      uid: String(item.uid || ''),
      level: levelOf(item.importance),
      category: item.category || 'другое',
      subject: item.subject || '(без темы)',
      from: item.from || '',
      summary: item.summary || '',
      action: item.action || '',
      date: toDate(item.date),
      link: item.link || '#'
    };
  }

  function mapHistory(entry) {
    return {
      level: levelOf(entry.importance),
      subject: entry.subject || '(без темы)',
      category: entry.category || '',
      summary: entry.summary || '',
      action: entry.action || '',
      link: entry.link || '',
      date: toDate(entry.date),
      processed: toDate(entry.processed)
    };
  }

  var data = {
    items: [], history: [], total: 0,
    generated: '', revision: 0, running: false, complete: true,
    scanned: 0, target: 0, note: ''
  };
  var state = { filter: 'all', sort: 'important', hsort: 'important' };
  try {
    var saved = JSON.parse(localStorage.getItem('maillens.view') || '{}');
    if (saved.filter) state.filter = saved.filter;
    if (saved.sort) state.sort = saved.sort;
    if (saved.hsort) state.hsort = saved.hsort;
  } catch (error) { /* private mode */ }

  function saveView() {
    try { localStorage.setItem('maillens.view', JSON.stringify(state)); } catch (error) { /* ignore */ }
  }

  var list = document.getElementById('list');
  var toolbar = document.getElementById('toolbar');
  var listEmpty = document.getElementById('listEmpty');
  var listEmptyText = document.getElementById('listEmptyText');
  var resetFilter = document.getElementById('resetFilter');
  var banner = document.getElementById('progressBanner');
  var progressText = document.getElementById('progressText');
  var progressBar = document.getElementById('progressBar');
  var progressWrap = document.getElementById('progressBarWrap');
  var stateEmpty = document.getElementById('stateEmpty');
  var stateError = document.getElementById('stateError');
  var historyList = document.getElementById('historyList');
  var historySection = document.getElementById('historySection');
  var historyCount = document.getElementById('historyCount');
  var countChip = document.getElementById('countChip');
  var pendingChip = document.getElementById('pendingChip');
  var pendingCount = document.getElementById('pendingCount');
  var readAllWrap = document.getElementById('readAllWrap');
  var readAllButton = document.getElementById('readAll');
  var readAllLabel = document.getElementById('readAllLabel');
  var readAllCount = document.getElementById('readAllCount');
  var liveStatus = document.getElementById('liveStatus');
  var noteBanner = document.getElementById('noteBanner');
  var noteText = document.getElementById('noteText');

  function cardHtml(item) {
    var sender = parseFrom(item.from);
    var action = item.action
      ? '<div class="action"><span class="action-label">Что сделать</span>' +
        '<p class="action-text">' + esc(item.action) + '</p></div>'
      : '';
    var mark = item.uid
      ? '<button class="btn btn-ghost mark" type="button" data-uid="' + esc(item.uid) + '">' +
        ICONS.check + 'Прочитано</button>'
      : '';

    return '<details class="card ' + item.level + '" data-uid="' + esc(item.uid) + '">' +
      '<summary>' +
        '<span class="badge"><span class="badge-dot" aria-hidden="true"></span>' + LEVELS[item.level] + '</span>' +
        '<span class="card-main">' +
          '<span class="subject">' + esc(item.subject) + '</span>' +
          '<span class="from" title="' + esc(sender.email) + '">' + esc(sender.name) + '</span>' +
        '</span>' +
        '<time class="card-date" datetime="' + item.date.toISOString() + '" title="' + esc(fullDate(item.date)) + '">' +
          humanDate(item.date) +
        '</time>' +
        '<span class="chev" aria-hidden="true">' + ICONS.chevron + '</span>' +
      '</summary>' +
      '<div class="card-body">' +
        '<p class="card-meta"><span class="cat">' + esc(item.category) + '</span>' +
          '<span>' + esc(fullDate(item.date)) + '</span></p>' +
        '<p class="card-summary">' + esc(item.summary) + '</p>' +
        action +
        '<div class="card-actions">' +
          '<a class="btn btn-primary" href="' + esc(safeLink(item.link)) + '" target="_blank" rel="noopener">' +
            ICONS.gmail + 'Открыть в Gmail</a>' +
          mark +
        '</div>' +
      '</div>' +
    '</details>';
  }

  function historyRowHtml(entry) {
    var head = '<summary class="h-row ' + entry.level + '">' +
      '<span class="h-dot" aria-hidden="true"></span>' +
      '<span class="h-subject"><span class="sr-only">' + LEVELS[entry.level] + ' важность: </span>' +
        esc(entry.subject) + '</span>' +
      '<time class="h-date" datetime="' + entry.date.toISOString() + '">' + humanDate(entry.date) + '</time>' +
      '<span class="chev" aria-hidden="true">' + ICONS.chevron + '</span>' +
      '</summary>';
    var meta = '';
    if (entry.category) meta += '<span class="cat">' + esc(entry.category) + '</span>';
    meta += '<span>получено ' + esc(fullDate(entry.date)) + '</span>';
    meta += '<span>прочитано ' + esc(fullDate(entry.processed)) + '</span>';
    var parts = '<p class="h-meta">' + meta + '</p>';
    if (entry.summary) {
      parts += '<p class="card-summary">' + esc(entry.summary) + '</p>';
    } else {
      parts += '<p class="h-note">Краткое содержание не сохранилось: ' +
        'запись сделана до обновления.</p>';
    }
    if (entry.action) {
      parts += '<div class="action"><span class="action-label">Что сделать</span>' +
        '<p class="action-text">' + esc(entry.action) + '</p></div>';
    }
    var link = entry.link || ('https://mail.google.com/mail/u/0/#search/' + encodeURIComponent(entry.subject));
    parts += '<div class="card-actions"><a class="btn btn-primary" href="' + esc(safeLink(link)) +
      '" target="_blank" rel="noopener">' + ICONS.gmail + 'Открыть в Gmail</a></div>';
    return '<li class="h-wrap"><details class="h-item">' + head +
      '<div class="h-body">' + parts + '</div></details></li>';
  }

  function compare(mode, a, b) {
    if (mode === 'important') return (ORDER[a.level] - ORDER[b.level]) || (b.date - a.date);
    if (mode === 'newest') return b.date - a.date;
    if (mode === 'oldest') return a.date - b.date;
    if (mode === 'sender') return parseFrom(a.from).name.localeCompare(parseFrom(b.from).name, 'ru');
    return 0;
  }

  function visibleItems() {
    var items = data.items.slice();
    if (state.filter !== 'all') {
      items = items.filter(function (item) { return item.level === state.filter; });
    }
    items.sort(function (a, b) { return compare(state.sort, a, b); });
    return items;
  }

  // actionableItems is the current selection that can actually be marked:
  // the visible cards that still carry a UID.
  function actionableItems() {
    return visibleItems().filter(function (item) { return item.uid; });
  }

  // filterSuffix names the active importance filter for the confirmation text.
  function filterSuffix() {
    return state.filter === 'all' ? '' : ' «' + LEVELS[state.filter] + '»';
  }

  // updateReadAll keeps the button badge and label on the current selection.
  function updateReadAll() {
    var count = actionableItems().length;
    if (readAllCount) readAllCount.textContent = String(count);
    if (readAllButton) readAllButton.disabled = count === 0;
    if (readAllLabel && !readAllArmed) readAllLabel.textContent = 'Прочитать все';
  }

  function renderFilters() {
    var buttons = document.querySelectorAll('#filters .seg-btn');
    for (var i = 0; i < buttons.length; i += 1) {
      var key = buttons[i].getAttribute('data-filter');
      var count = key === 'all'
        ? data.items.length
        : data.items.filter(function (item) { return item.level === key; }).length;
      buttons[i].querySelector('.seg-count').textContent = count;
      buttons[i].setAttribute('aria-pressed', state.filter === key ? 'true' : 'false');
    }
    var select = document.getElementById('sortSelect');
    if (select) select.value = state.sort;
  }

  function renderList() {
    var open = {};
    var opened = list.querySelectorAll('details[open]');
    for (var i = 0; i < opened.length; i += 1) open[opened[i].getAttribute('data-uid')] = true;

    var shown = visibleItems();
    list.innerHTML = shown.map(cardHtml).join('');

    Object.keys(open).forEach(function (uid) {
      var card = list.querySelector('details[data-uid="' + cssEscape(uid) + '"]');
      if (card) card.open = true;
    });

    var filteredOut = state.filter !== 'all' && shown.length === 0;
    listEmpty.hidden = shown.length > 0 || data.items.length === 0;
    listEmptyText.textContent = filteredOut
      ? 'По фильтру «' + LEVELS[state.filter] + '» новых писем нет.'
      : 'Новых писем не осталось — всё разобрано.';
    resetFilter.hidden = !filteredOut;

    if (liveStatus) {
      liveStatus.textContent = shown.length
        ? 'Показано ' + shown.length + ' ' + plural(shown.length, 'письмо', 'письма', 'писем')
        : 'Список пуст';
    }
    updateReadAll();
    return shown.length;
  }

  function renderHistory() {
    var rows = data.history.slice();
    rows.sort(function (a, b) {
      if (state.hsort === 'important') return (ORDER[a.level] - ORDER[b.level]) || (b.date - a.date);
      return b.date - a.date;
    });
    historyCount.textContent = rows.length;
    historyList.innerHTML = rows.length
      ? rows.map(historyRowHtml).join('')
      : '<li class="h-empty">Пока ничего не обработано.</li>';
    var buttons = document.querySelectorAll('#historySort .seg-btn');
    for (var i = 0; i < buttons.length; i += 1) {
      buttons[i].setAttribute(
        'aria-pressed', buttons[i].getAttribute('data-hsort') === state.hsort ? 'true' : 'false'
      );
    }
    historySection.hidden = rows.length === 0;
  }

  function renderEmptyState() {
    var empty = data.items.length === 0;
    stateEmpty.hidden = !empty;
    toolbar.hidden = empty;
    list.hidden = empty;
    if (readAllWrap) readAllWrap.hidden = empty;
    updateReadAll();
    if (pendingChip) {
      pendingChip.hidden = !data.pending;
      if (pendingCount) pendingCount.textContent = String(data.pending);
      var pendingWords = pendingChip.lastChild;
      if (pendingWords && data.pending) {
        pendingWords.textContent = ' ' + plural(data.pending, 'письмо', 'письма', 'писем');
      }
    }
    if (noteBanner) {
      var text = data.note || '';
      noteBanner.hidden = !text;
      if (noteText) noteText.textContent = text;
    }
  }

  function renderProgress() {
    if (!banner) return;
    var hasItems = data.items.length > 0;
    var running = data.running === true;
    var interrupted = !running && data.complete === false && data.generated !== '';
    banner.hidden = !hasItems || (!running && !interrupted);
    if (banner.hidden) return;
    var title = document.getElementById('progressTitle');
    var spinner = document.getElementById('progressSpinner');
    if (!running) {
      if (title) title.textContent = 'Сбор прервался';
      progressText.textContent = 'Дайджест может быть неполным. Запусти сбор ещё раз.';
      if (spinner) spinner.hidden = true;
      if (progressWrap) progressWrap.hidden = true;
      return;
    }
    if (title) title.textContent = 'Идёт сбор дайджеста';
    if (spinner) spinner.hidden = false;
    if (progressWrap) progressWrap.hidden = false;
    var target = data.target || 0;
    var scanned = Math.min(data.scanned || 0, target);
    if (target > 0) {
      var progressMessage = 'Обработано ' + scanned + ' из ' + target + ' найденных.';
      if (data.pending > 0 && scanned >= target) {
        progressMessage += ' Ещё ' + data.pending + ' ' +
          plural(data.pending, 'письмо ждёт', 'письма ждут', 'писем ждут') + ' следующего запуска.';
      }
      progressText.textContent = progressMessage;
      progressWrap.setAttribute('aria-valuenow', String(scanned));
      progressWrap.setAttribute('aria-valuemax', String(target));
      progressBar.style.width = Math.round(scanned / target * 100) + '%';
    } else {
      progressText.textContent = 'Ищу непрочитанные письма.';
      progressBar.style.width = '0%';
    }
  }

  function renderAll() {
    renderFilters();
    renderList();
    renderHistory();
    renderEmptyState();
    renderProgress();
    if (countChip) {
      countChip.textContent = data.items.length + ' ' + plural(data.items.length, 'письмо', 'письма', 'писем');
    }
  }

  function renderError() {
    stateError.hidden = false;
    stateEmpty.hidden = true;
    toolbar.hidden = true;
    list.hidden = true;
    banner.hidden = true;
  }

  var lastKey = null;

  function applyPayload(payload, forceRender) {
    data = {
      items: (payload.items || []).map(mapItem),
      history: (payload.history || []).map(mapHistory),
      total: payload.total || 0,
      generated: payload.generated || '',
      revision: payload.revision || 0,
      running: payload.running === true,
      complete: payload.complete !== false,
      scanned: payload.scanned || 0,
      target: payload.target || 0,
      pending: payload.pending || 0,
      note: payload.note || ''
    };
    var key = [
      data.revision, data.generated, data.items.length, data.note,
      data.running ? '1' : '0', data.complete ? '1' : '0'
    ].join('|');
    if (forceRender || lastKey === null || key !== lastKey) {
      lastKey = key;
      renderAll();
    } else {
      renderProgress();
    }
    stateError.hidden = true;
    document.body.dataset.live = '1';
  }

  async function refresh(forceRender) {
    try {
      var response = await fetch('/api/digest', { cache: 'no-store' });
      if (!response.ok) throw new Error('status ' + response.status);
      applyPayload(await response.json(), forceRender);
    } catch (error) {
      renderError();
    }
  }

  // The shared run controller already polls while a run is active; reuse its
  // payload instead of issuing a second request.
  document.addEventListener('maillens:digest', function (event) {
    if (!event.detail) return;
    try {
      applyPayload(event.detail, false);
    } catch (error) { /* malformed payload is ignored */ }
  });

  document.addEventListener('maillens:run-complete', function () {
    refresh(true);
  });

  var toastTimer = null;
  function toast(text) {
    var element = document.getElementById('toast');
    if (!element) return;
    element.textContent = text;
    element.classList.add('show');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () { element.classList.remove('show'); }, 2600);
  }

  document.getElementById('filters').addEventListener('click', function (event) {
    var button = event.target.closest('.seg-btn');
    if (!button) return;
    state.filter = button.getAttribute('data-filter');
    saveView();
    renderFilters();
    renderList();
  });

  document.getElementById('sortSelect').addEventListener('change', function (event) {
    state.sort = event.target.value;
    saveView();
    renderList();
  });

  document.getElementById('historySort').addEventListener('click', function (event) {
    var button = event.target.closest('.seg-btn');
    if (!button) return;
    state.hsort = button.getAttribute('data-hsort');
    saveView();
    renderHistory();
  });

  resetFilter.addEventListener('click', function () {
    state.filter = 'all';
    saveView();
    renderFilters();
    renderList();
  });

  list.addEventListener('click', async function (event) {
    var button = event.target.closest('.mark');
    if (!button) return;
    event.preventDefault();
    var uid = button.getAttribute('data-uid');
    var card = button.closest('details');
    button.disabled = true;
    if (card) card.classList.add('is-leaving');
    try {
      var response = await fetch('/api/mark', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ uid: uid })
      });
      if (response.status === 409) {
        toast('Идёт сбор дайджеста, попробуй через минуту.');
        button.disabled = false;
        if (card) card.classList.remove('is-leaving');
        return;
      }
      if (!response.ok) throw new Error('status ' + response.status);
      var item = data.items.filter(function (entry) { return entry.uid === uid; })[0];
      if (item) toast('«' + shorten(item.subject, 40) + '» — в истории');
      if (card) card.remove();
      await refresh(true);
    } catch (error) {
      toast('Не удалось пометить письмо. Попробуй ещё раз.');
      button.disabled = false;
      if (card) card.classList.remove('is-leaving');
    }
  });

  var readAllArmed = false;
  var readAllTimer = null;

  function disarmReadAll() {
    readAllArmed = false;
    if (readAllTimer !== null) {
      clearTimeout(readAllTimer);
      readAllTimer = null;
    }
    if (readAllButton) readAllButton.disabled = false;
    if (readAllLabel) readAllLabel.textContent = 'Прочитать все';
  }

  if (readAllButton) {
    readAllButton.addEventListener('click', async function () {
      var targets = actionableItems();
      if (!targets.length) {
        toast('В этом фильтре нечего убирать.');
        return;
      }
      if (!readAllArmed) {
        readAllArmed = true;
        readAllLabel.textContent = 'Точно убрать ' + targets.length + filterSuffix() + '?';
        readAllTimer = setTimeout(disarmReadAll, 5000);
        return;
      }
      disarmReadAll();
      readAllButton.disabled = true;
      try {
        var response = await fetch('/api/mark-all', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            uids: targets.map(function (item) { return item.uid; }),
            revision: data.revision
          })
        });
        var payload = {};
        try { payload = await response.json(); } catch (parseError) { payload = {}; }
        if (response.status === 409) {
          if (payload.status === 'stale') {
            toast('Список обновился. Показываю актуальные письма.');
            await refresh(true);
          } else {
            toast('Идёт сбор дайджеста, попробуй через минуту.');
            readAllButton.disabled = false;
          }
          return;
        }
        if (!response.ok) throw new Error('status ' + response.status);
        var message = 'Убрано ' + (payload.marked || 0);
        if (payload.already) message += ', уже было ' + payload.already;
        if (payload.skipped) message += ', пропущено ' + payload.skipped;
        toast(message + '.');
        await refresh(true);
      } catch (error) {
        toast('Не удалось убрать письма. Попробуй ещё раз.');
        readAllButton.disabled = false;
      }
    });
  }

  var pollTimer = null;

  function startPolling() {
    if (pollTimer === null) {
      pollTimer = setInterval(function () { refresh(false); }, 8000);
    }
  }

  function stopPolling() {
    if (pollTimer !== null) {
      clearInterval(pollTimer);
      pollTimer = null;
    }
  }

  // A background tab or a paused WebView does not need eight-second polls.
  // Returning to the app refreshes immediately instead of waiting for a tick.
  document.addEventListener('visibilitychange', function () {
    if (document.visibilityState === 'visible') {
      refresh(true);
      startPolling();
    } else {
      stopPolling();
    }
  });

  refresh(true);
  startPolling();
})();
