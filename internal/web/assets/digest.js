/* MailLens — digest page: entries, filters, search, sort, ledger, verdict. */
(function () {
  'use strict';

  var MONTHS_SHORT = ['янв', 'фев', 'мар', 'апр', 'мая', 'июн', 'июл', 'авг', 'сен', 'окт', 'ноя', 'дек'];
  var MONTHS_FULL = ['января', 'февраля', 'марта', 'апреля', 'мая', 'июня', 'июля', 'августа', 'сентября', 'октября', 'ноября', 'декабря'];
  var LEVEL_LABEL = { high: 'высокая', medium: 'средняя', low: 'низкая' };
  var LEVEL_TABS = { high: 'высокие', medium: 'средние', low: 'низкие' };
  var ORDER = { high: 0, medium: 1, low: 2 };

  function pad2(value) { return value < 10 ? '0' + value : String(value); }
  function startOfDay(date) { return new Date(date.getFullYear(), date.getMonth(), date.getDate()); }
  function dayDiff(date) { return Math.round((startOfDay(new Date()) - startOfDay(date)) / 86400000); }
  function clock(date) { return pad2(date.getHours()) + ':' + pad2(date.getMinutes()); }

  function dayLabel(date) {
    var diff = dayDiff(date);
    if (diff <= 0) return 'Сегодня';
    if (diff === 1) return 'Вчера';
    return date.getDate() + ' ' + MONTHS_FULL[date.getMonth()];
  }

  function timeLabel(date) {
    if (dayDiff(date) === 0) return clock(date);
    if (date.getFullYear() === new Date().getFullYear()) {
      return date.getDate() + ' ' + MONTHS_SHORT[date.getMonth()];
    }
    return pad2(date.getDate()) + '.' + pad2(date.getMonth() + 1) + '.' + date.getFullYear();
  }

  // dateLabel names the day as well as the time, so a card never shows only
  // the clock time. The ledger keeps timeLabel, which is shorter.
  function dateLabel(date) {
    var diff = dayDiff(date);
    if (diff === 0) return 'сегодня ' + clock(date);
    if (diff === 1) return 'вчера ' + clock(date);
    return timeLabel(date);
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

  function domainOf(email) {
    var at = String(email || '').lastIndexOf('@');
    return at < 0 ? '' : String(email).slice(at + 1);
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

  // gmailQuery builds the full search query copied on a phone. The server
  // sends item.search; the local form keeps an older payload usable.
  function gmailQuery(item) {
    if (item && item.search) return String(item.search);
    var messageID = String((item && item.message_id) || '').trim();
    var lower = messageID.toLowerCase();
    var usable = messageID &&
      lower.indexOf('smtpin_added_broken') === -1 &&
      lower.indexOf('smtp_in_added_broken') === -1 &&
      !/@mx\.google\.com$/.test(lower);
    if (usable) return 'rfc822msgid:' + messageID;
    var parts = [];
    var email = parseFrom((item && item.from) || '').email;
    var at = email.lastIndexOf('@');
    var sender = '';
    if (at > 0 && at < email.length - 1) {
      sender = email.slice(at + 1).toLowerCase();
    } else {
      // Mirror the Go sender fallback: the raw From value, trimmed of angle
      // brackets and quotes, when no address could be extracted.
      var raw = String((item && item.from) || '').trim();
      var lt = raw.lastIndexOf('<');
      var gt = raw.lastIndexOf('>');
      if (lt >= 0 && gt > lt + 1) raw = raw.slice(lt + 1, gt);
      sender = raw.replace(/^["'\s]+|["'\s]+$/g, '');
    }
    if (sender) parts.push('from:(' + sender + ')');
    var subject = String((item && item.subject) || '').trim();
    if (subject === '(без темы)') subject = '';
    if (subject) {
      parts.push('subject:("' + subject.replace(/\\/g, '\\\\').replace(/"/g, '\\"') + '")');
    }
    return parts.join(' ') || subject;
  }

  function itemLink(item) {
    if (item && item.link) return item.link;
    if (item && item.gmail_id) {
      return 'https://mail.google.com/mail/u/0/#all/' + String(item.gmail_id).toLowerCase();
    }
    return '';
  }

  function mapItem(item) {
    return {
      uid: String(item.uid || ''),
      level: levelOf(item.importance),
      badge: item.importance || LEVEL_LABEL[levelOf(item.importance)],
      category: item.category || 'другое',
      subject: item.subject || '(без темы)',
      from: item.from || '',
      summary: item.summary || '',
      action: item.action || '',
      date: toDate(item.date),
      link: itemLink(item),
      search: gmailQuery(item)
    };
  }

  function mapHistory(entry) {
    return {
      level: levelOf(entry.importance),
      badge: entry.importance || LEVEL_LABEL[levelOf(entry.importance)],
      subject: entry.subject || '(без темы)',
      from: entry.from || '',
      category: entry.category || '',
      summary: entry.summary || '',
      action: entry.action || '',
      link: itemLink(entry),
      search: gmailQuery(entry),
      date: toDate(entry.date),
      processed: toDate(entry.processed)
    };
  }

  var data = {
    items: [], history: [], generated: '', revision: 0,
    running: false, complete: true, scanned: 0, target: 0, pending: 0, note: '', mode: ''
  };
  var FILTERS = { all: true, high: true, medium: true, low: true };
  var SORTS = { important: true, newest: true, oldest: true, sender: true };
  var HISTORY_SORTS = { date: true, important: true };
  var state = { filter: 'all', sort: 'important', hsort: 'date' };
  try {
    var saved = JSON.parse(localStorage.getItem('maillens.digest') || '{}');
    if (!saved || typeof saved !== 'object') saved = {};
    // Unknown values from an older version must not leave the list empty
    // under «По фильтру «undefined»»: only documented keys are restored.
    if (FILTERS[saved.filter] === true) state.filter = saved.filter;
    if (SORTS[saved.sort] === true) state.sort = saved.sort;
    if (HISTORY_SORTS[saved.hsort] === true) state.hsort = saved.hsort;
  } catch (error) { /* private mode */ }

  function saveView() {
    try { localStorage.setItem('maillens.digest', JSON.stringify(state)); } catch (error) { /* ignore */ }
  }

  // currentAccount is the mailbox the page was rendered for. Mark requests
  // carry it explicitly so a background tab cannot label another mailbox.
  function currentAccount() {
    return document.body ? (document.body.getAttribute('data-account') || '') : '';
  }

  var list = document.getElementById('list');
  var listEmpty = document.getElementById('listEmpty');
  var listEmptyText = document.getElementById('listEmptyText');
  var resetFilter = document.getElementById('resetFilter');
  var stateEmpty = document.getElementById('stateEmpty');
  var stateError = document.getElementById('stateError');
  var toolbar = document.getElementById('toolbar');
  var searchInput = document.getElementById('digest-search');
  var sortSelect = document.getElementById('sortSelect');
  var filters = document.getElementById('filters');
  var historyList = document.getElementById('historyList');
  var historySection = document.getElementById('historySection');
  var historyCount = document.getElementById('historyCount');
  var historySort = document.getElementById('historySort');
  var verdict = document.getElementById('verdict');
  var verdictLine = document.getElementById('verdictLine');
  var verdictNote = document.getElementById('verdictNote');
  var verdictBar = document.getElementById('verdictBar');
  var verdictFill = document.getElementById('verdictFill');
  var verdictLink = document.getElementById('verdictLink');
  var statCount = document.getElementById('statCount');
  var statCountLabel = document.getElementById('statCountLabel');
  var statMinutes = document.getElementById('statMinutes');
  var statMinutesWrap = document.getElementById('statMinutesWrap');
  var readAllWrap = document.getElementById('readAllWrap');
  var readAllButton = document.getElementById('readAll');
  var readAllLabel = document.getElementById('readAllLabel');
  var readAllCount = document.getElementById('readAllCount');
  var liveStatus = document.getElementById('liveStatus');
  var retryButton = document.getElementById('retryDigest');
  var detailSheet = document.getElementById('detailSheet');
  var detailMeta = document.getElementById('detailMeta');
  var detailTitle = document.getElementById('detailTitle');
  var detailSummary = document.getElementById('detailSummary');
  var detailAction = document.getElementById('detailAction');
  var detailActionText = document.getElementById('detailActionText');
  var detailGmail = document.getElementById('detailGmail');
  var detailRead = document.getElementById('detailRead');
  var detailClose = document.querySelector('[data-detail-close]');
  var toast = typeof window.MailLensToast === 'function'
    ? window.MailLensToast
    : function () { /* the shared shell always defines it */ };

  // openDetail fills the native dialog from the card DOM. The card already
  // contains the AI summary and action, so grid view does not need a second
  // data path or a round trip.
  function openDetail(card) {
    if (!detailSheet || !card) return;
    var from = card.querySelector('.entry-from');
    var category = card.querySelector('.entry-cat');
    var flag = card.querySelector('.entry-flag');
    var title = card.querySelector('.entry-title');
    var summary = card.querySelector('.entry-summary');
    var action = card.querySelector('.entry-action');
    var gmail = card.querySelector('.entry-gmail');
    var read = card.querySelector('.entry-read');

    var meta = [];
    if (from) meta.push(from.textContent.trim());
    var time = card.querySelector('.entry-time');
    if (time) meta.push(time.getAttribute('title') || time.textContent.trim());
    if (category) meta.push(category.textContent.trim());
    if (flag) meta.push(flag.textContent.trim());
    detailMeta.textContent = meta.join(' · ');
    detailTitle.textContent = title ? title.textContent : '';
    detailSummary.textContent = summary && summary.textContent.trim()
      ? summary.textContent
      : 'Модель не оставила описания для этого письма.';
    if (action && action.textContent.trim()) {
      detailAction.hidden = false;
      detailActionText.textContent = action.textContent.trim();
    } else {
      detailAction.hidden = true;
    }
    detailGmail.href = gmail ? gmail.href : '#';
    detailGmail.setAttribute('data-search', gmail ? (gmail.getAttribute('data-search') || '') : '');
    detailGmail.setAttribute('data-subject', gmail ? (gmail.getAttribute('data-subject') || '') : '');
    if (read && read.getAttribute('data-uid')) {
      detailRead.hidden = false;
      detailRead.setAttribute('data-uid', read.getAttribute('data-uid'));
      detailRead.disabled = false;
    } else {
      detailRead.hidden = true;
      detailRead.removeAttribute('data-uid');
    }
    if (typeof detailSheet.showModal === 'function') {
      detailSheet.showModal();
    } else {
      detailSheet.setAttribute('open', '');
    }
    if (detailClose) detailClose.focus();
  }

  function closeDetail() {
    if (!detailSheet) return;
    if (typeof detailSheet.close === 'function') detailSheet.close();
    else detailSheet.removeAttribute('open');
  }

  function entryHtml(item) {
    var sender = parseFrom(item.from);
    var domain = domainOf(sender.email);
    var iso = item.date.toISOString();
    var action = item.action
      ? '<div class="entry-do"><span class="entry-do-label">Что сделать</span>' +
        '<a class="entry-action" href="' + esc(safeLink(item.link)) + '" target="_blank" rel="noopener">' +
        esc(item.action) + '</a></div>'
      : '';
    var read = item.uid
      ? '<button class="entry-read" type="button" data-uid="' + esc(item.uid) + '"' +
        ' aria-label="Пометить прочитанным: ' + esc(item.subject) + '">Прочитано</button>'
      : '';
    var showDomain = domain && sender.name.indexOf('@') === -1 &&
      domain.toLowerCase() !== sender.name.toLowerCase();
    var domainHtml = showDomain
      ? '<span class="entry-domain" title="' + esc(sender.email) + '">' + esc(domain) + '</span>'
      : '';
    var summary = item.summary
      ? '<p class="entry-summary">' + esc(item.summary) + '</p>'
      : '';
    return '<article class="entry" data-priority="' + item.level + '" data-time="' + esc(iso) +
      '" data-from="' + esc(sender.name) + '" data-uid="' + esc(item.uid) + '">' +
      '<div class="entry-when" aria-hidden="true">' +
        '<time class="entry-time" datetime="' + esc(iso) + '" title="' + esc(fullDate(item.date)) + '">' + dateLabel(item.date) + '</time>' +
        '<span class="entry-cat">' + esc(item.category) + '</span>' +
      '</div>' +
      '<div class="entry-mark" aria-hidden="true"><span class="mark"></span></div>' +
      '<div class="entry-body">' +
        '<div class="entry-meta">' +
          '<time class="entry-time-inline" datetime="' + esc(iso) + '" title="' + esc(fullDate(item.date)) + '">' + dateLabel(item.date) + '</time>' +
          '<span class="entry-sender">' +
            '<span class="entry-from">' + esc(sender.name) + '</span>' + domainHtml +
          '</span>' +
          '<span class="entry-cat-inline">' + esc(item.category) + '</span>' +
          '<span class="entry-flag">' + esc(item.badge) + '</span>' +
        '</div>' +
        '<h2 class="entry-title">' + esc(item.subject) + '</h2>' +
        '<div class="entry-main">' + summary + action +
          '<div class="entry-actions">' +
            '<button class="entry-detail" type="button" aria-label="Показать описание: ' + esc(item.subject) + '">' +
            '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true">' +
            '<circle cx="12" cy="12" r="8.5"></circle><path d="M12 8.2v.2M12 11v5"></path></svg>' +
            '<span class="detail-label">Описание</span></button>' +
            '<a class="entry-gmail" href="' + esc(safeLink(item.link)) + '" target="_blank" rel="noopener"' +
            ' data-subject="' + esc(item.subject) + '" data-search="' + esc(item.search) + '"' +
            ' aria-label="Открыть в Gmail: ' + esc(item.subject) + '">' +
            '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true">' +
            '<rect x="3" y="5.5" width="18" height="13" rx="1.5"></rect><path d="M3.6 6.6l8.4 6 8.4-6"></path></svg>' +
            '<span class="gmail-label">Gmail</span></a>' + read +
          '</div>' +
        '</div>' +
      '</div>' +
    '</article>';
  }

  function ledgerRowHtml(entry) {
    var link = entry.link ||
      ('https://mail.google.com/mail/u/0/#search/' + encodeURIComponent(entry.search || entry.subject));
    var meta = '';
    if (entry.category) meta += '<span>' + esc(entry.category) + '</span>';
    meta += '<span>получено ' + esc(fullDate(entry.date)) + '</span>';
    if (entry.processed.getTime() > 0) meta += '<span>прочитано ' + esc(fullDate(entry.processed)) + '</span>';
    var summary = entry.summary
      ? '<p class="entry-summary">' + esc(entry.summary) + '</p>'
      : '<p class="entry-summary">Краткое содержание не сохранилось: запись сделана до обновления.</p>';
    var action = entry.action
      ? '<p class="entry-summary"><b>Что сделать:</b> ' + esc(entry.action) + '</p>'
      : '';
    var dot = 'dot';
    if (entry.level === 'medium') dot += ' is-accent';
    if (entry.level === 'high') dot += ' is-err';
    return '<details class="ledger-item"><summary class="ledger-row">' +
      '<span class="' + dot + '" aria-hidden="true"></span>' +
      '<span class="ledger-title"><span class="sr-only">' + LEVEL_LABEL[entry.level] + ' важность: </span>' +
      esc(entry.subject) + '</span>' +
      '<span class="ledger-cat">' + esc(entry.category) + '</span>' +
      '<span class="ledger-date">' + timeLabel(entry.date) + '</span>' +
      '</summary>' +
      '<div class="ledger-detail">' +
        '<p class="ledger-meta">' + meta + '</p>' + summary + action +
        '<a class="entry-gmail" href="' + esc(safeLink(link)) + '" target="_blank" rel="noopener"' +
        ' data-subject="' + esc(entry.subject) + '" data-search="' + esc(entry.search) + '">' +
        '<svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true">' +
        '<rect x="3" y="5.5" width="18" height="13" rx="1.5"></rect><path d="M3.6 6.6l8.4 6 8.4-6"></path></svg>' +
        'Открыть в Gmail</a>' +
      '</div>' +
    '</details>';
  }

  function compare(mode, a, b) {
    if (mode === 'important') return (ORDER[a.level] - ORDER[b.level]) || (b.date - a.date);
    if (mode === 'newest') return b.date - a.date;
    if (mode === 'oldest') return a.date - b.date;
    if (mode === 'sender') return parseFrom(a.from).name.localeCompare(parseFrom(b.from).name, 'ru');
    return 0;
  }

  function visibleItems() {
    var query = normalize(searchInput ? searchInput.value : '');
    var items = data.items.slice();
    if (state.filter !== 'all') {
      items = items.filter(function (item) { return item.level === state.filter; });
    }
    if (query) {
      items = items.filter(function (item) {
        var sender = parseFrom(item.from);
        return normalize([
          sender.name, domainOf(sender.email), item.category, item.subject, item.summary
        ].join(' ')).indexOf(query) !== -1;
      });
    }
    items.sort(function (a, b) { return compare(state.sort, a, b); });
    return items;
  }

  function normalize(value) {
    return String(value || '').toLowerCase().replace(/\s+/g, ' ').trim();
  }

  function actionableItems() {
    return visibleItems().filter(function (item) { return item.uid; });
  }

  function filterSuffix() {
    return state.filter === 'all' ? '' : ' «' + LEVEL_TABS[state.filter] + '»';
  }

  // updateReadAll keeps the button disabled while the confirmation guard is
  // active or the requests are in flight, so a double click cannot send the
  // mark twice and a poll cannot re-enable a busy button.
  function updateReadAll() {
    var count = actionableItems().length;
    if (readAllCount) readAllCount.textContent = String(count);
    if (readAllButton) {
      readAllButton.disabled = count === 0 || readAllBusy || (readAllArmed && readAllGuarded);
    }
    if (readAllLabel && !readAllArmed) readAllLabel.textContent = 'Прочитать все';
  }

  function renderFilters() {
    if (!filters) return;
    var buttons = filters.querySelectorAll('[data-filter]');
    for (var i = 0; i < buttons.length; i += 1) {
      var key = buttons[i].getAttribute('data-filter');
      var count = key === 'all'
        ? data.items.length
        : data.items.filter(function (item) { return item.level === key; }).length;
      var badge = buttons[i].querySelector('em');
      if (badge) badge.textContent = count;
      buttons[i].setAttribute('aria-pressed', state.filter === key ? 'true' : 'false');
    }
    if (sortSelect) sortSelect.value = state.sort;
  }

  function renderList() {
    var open = {};
    var opened = list.querySelectorAll('details[open]');
    for (var i = 0; i < opened.length; i += 1) open[opened[i].getAttribute('data-uid')] = true;

    var shown = visibleItems();
    list.innerHTML = shown.map(entryHtml).join('');
    list.hidden = data.items.length === 0;

    Object.keys(open).forEach(function (uid) {
      var card = list.querySelector('details[data-uid="' + cssEscape(uid) + '"]');
      if (card) card.open = true;
    });

    var filteredOut = state.filter !== 'all' && shown.length === 0 && data.items.length > 0;
    var searchedOut = state.filter === 'all' && shown.length === 0 && data.items.length > 0;
    if (listEmpty) listEmpty.hidden = shown.length > 0 || data.items.length === 0;
    if (listEmptyText) {
      listEmptyText.textContent = filteredOut
        ? 'По фильтру «' + LEVEL_TABS[state.filter] + '» писем нет.'
        : (searchedOut ? 'По этому запросу писем нет.' : 'Новых писем по этому фильтру нет.');
    }
    if (resetFilter) resetFilter.hidden = !(filteredOut || searchedOut);

    if (liveStatus) {
      liveStatus.textContent = shown.length
        ? 'Показано ' + shown.length + ' ' + plural(shown.length, 'письмо', 'письма', 'писем')
        : 'Список пуст';
    }
    updateReadAll();
  }

  function renderHistory() {
    var rows = data.history.slice();
    rows.sort(function (a, b) {
      if (state.hsort === 'important') return (ORDER[a.level] - ORDER[b.level]) || (b.date - a.date);
      return b.date - a.date;
    });
    var groups = [];
    var index = {};
    rows.forEach(function (entry) {
      var label = dayLabel(entry.date);
      if (!(label in index)) {
        index[label] = groups.length;
        groups.push({ label: label, rows: [] });
      }
      groups[index[label]].rows.push(entry);
    });
    var summary = groups.slice(0, 2).map(function (group) {
      return group.label.toLowerCase() + ' — ' + group.rows.length + ' ' +
        plural(group.rows.length, 'письмо', 'письма', 'писем');
    }).join(', ');
    if (historyCount) historyCount.textContent = summary;
    if (historyList) {
      historyList.innerHTML = groups.map(function (group) {
        return '<p class="ledger-day">' + esc(group.label) + '</p>' +
          group.rows.map(ledgerRowHtml).join('');
      }).join('');
    }
    if (historySection) historySection.hidden = rows.length === 0;
    if (historySort) {
      var buttons = historySort.querySelectorAll('[data-hsort]');
      for (var i = 0; i < buttons.length; i += 1) {
        buttons[i].setAttribute(
          'aria-pressed', buttons[i].getAttribute('data-hsort') === state.hsort ? 'true' : 'false'
        );
      }
    }
  }

  function setVerdict(line, note, mode, percent) {
    if (!verdict) return;
    verdict.classList.toggle('is-empty', mode === 'empty');
    verdict.classList.toggle('is-error', mode === 'error');
    if (verdictLine) verdictLine.textContent = line;
    if (verdictNote) verdictNote.textContent = note;
    var showBar = mode === 'running';
    if (verdictBar) verdictBar.hidden = !showBar;
    if (verdictFill) verdictFill.style.transform = 'scaleX(' + (showBar ? Math.max(0, Math.min(100, percent || 0)) / 100 : 0) + ')';
    if (verdictLink) verdictLink.hidden = mode !== 'error';
  }

  function counts() {
    var high = 0;
    var medium = 0;
    data.items.forEach(function (item) {
      if (item.level === 'high') high += 1;
      if (item.level === 'medium') medium += 1;
    });
    return { high: high, medium: medium, low: data.items.length - high - medium };
  }

  function renderVerdict() {
    var total = data.items.length;
    var byLevel = counts();
    if (data.running) {
      if (data.target > 0) {
        var percent = Math.round(Math.min(data.scanned, data.target) / data.target * 100);
        setVerdict(
          'Собираю дайджест: ' + data.scanned + ' из ' + data.target,
          'Дайджест появится здесь же, страница не перезагрузится.',
          'running',
          percent
        );
      } else {
        setVerdict('Собираю дайджест', 'Ищу непрочитанные письма. Обычно это занимает до минуты.', 'running', 0);
      }
      return;
    }
    if (!data.complete && data.generated) {
      setVerdict('Сбор прервался', 'Дайджест может быть неполным. Запустите обновление ещё раз.', 'error');
      return;
    }
    if (!data.generated || total === 0) {
      var note = data.note || 'Соберём письма за последние дни и покажем, что стоит прочитать.';
      if (data.generated) {
        var pending = data.pending > 0
          ? ' Ещё ' + data.pending + ' ' + plural(data.pending, 'письмо ждёт', 'письма ждут', 'писем ждут') + ' следующего запуска.'
          : '';
        setVerdict('Пока пусто', note + pending, 'empty');
      } else {
        setVerdict('Пока пусто', note, 'empty');
      }
      return;
    }
    var attention = byLevel.high + byLevel.medium;
    var line;
    if (attention === 0) line = 'Ничего срочного';
    else if (attention === 1) line = '1 письмо требует внимания';
    else line = attention + ' ' + plural(attention, 'письмо', 'письма', 'писем') + ' требуют внимания';
    var parts = [];
    parts.push(byLevel.high === 0 ? 'Высоких нет.' : 'Высоких — ' + byLevel.high + '.');
    parts.push('Средних — ' + byLevel.medium + ', низких — ' + byLevel.low + '.');
    var text = parts.join(' ');
    if (data.note) text += ' ' + data.note;
    if (data.pending > 0) {
      text += ' Ещё ' + data.pending + ' ' + plural(data.pending, 'письмо ждёт', 'письма ждут', 'писем ждут') + ' следующего запуска.';
    }
    setVerdict(line, text, attention === 0 ? 'empty' : 'ok');
  }

  function readingMinutes(items) {
    let chars = 0;
    for (let i = 0; i < items.length; i += 1) {
      chars += String(items[i].summary || '').length + String(items[i].action || '').length;
    }
    if (chars === 0) return items.length > 0 ? 1 : 0;
    return Math.max(1, Math.ceil(chars / 1200));
  }

  function renderStats() {
    var total = data.items.length;
    if (statCount) statCount.textContent = String(total);
    if (statCountLabel) statCountLabel.textContent = plural(total, 'письмо', 'письма', 'писем');
    var minutes = readingMinutes(data.items);
    if (statMinutesWrap) statMinutesWrap.hidden = minutes === 0;
    if (statMinutes) statMinutes.textContent = '~' + minutes + ' мин';
    var mode = document.getElementById('digestMode');
    if (mode) {
      mode.textContent = data.mode;
      mode.hidden = !data.mode;
    }
    var sideCount = document.querySelector('[data-side-count]');
    if (sideCount) sideCount.textContent = total + ' ' + plural(total, 'письмо', 'письма', 'писем');
    var sidePending = document.querySelector('[data-side-pending]');
    if (sidePending) sidePending.textContent = String(data.pending || 0);
    var navCount = document.querySelector('[data-nav-count]');
    if (navCount) navCount.textContent = String(total);
  }

  function renderEmptyState() {
    var empty = data.items.length === 0;
    if (stateEmpty) stateEmpty.hidden = !empty;
    if (readAllWrap) readAllWrap.hidden = empty;
    if (toolbar) toolbar.hidden = false;
    updateReadAll();
  }

  function renderAll() {
    renderFilters();
    renderList();
    renderHistory();
    renderStats();
    renderVerdict();
    renderEmptyState();
  }

  function renderError() {
    if (stateError) stateError.hidden = false;
    if (stateEmpty) stateEmpty.hidden = true;
    if (readAllWrap) readAllWrap.hidden = true;
    setVerdict(
      'Дайджест не собрался',
      'Сервер не ответил. Письма лежат в SQLite, ничего не потеряно.',
      'error'
    );
  }

  var lastKey = null;

  function applyPayload(payload, forceRender) {
    var incomingRevision = payload.revision || 0;
    // The cards belong to the mailbox that rendered the page. A payload with
    // another account_id means the mailbox was switched in another tab; the
    // page must reload instead of pairing its UIDs with the wrong account.
    var incomingAccount = typeof payload.account_id === 'string' ? payload.account_id : '';
    var pageAccount = currentAccount();
    if (incomingAccount && pageAccount && incomingAccount !== pageAccount) {
      window.location.reload();
      return;
    }
    // A slow poll started before a mark or a run may arrive after a newer
    // payload. Do not roll the page back to the older cards.
    if (incomingRevision < data.revision) return;
    data = {
      items: (payload.items || []).map(mapItem),
      history: (payload.history || []).map(mapHistory),
      generated: payload.generated || '',
      revision: incomingRevision,
      running: payload.running === true,
      complete: payload.complete !== false,
      scanned: payload.scanned || 0,
      target: payload.target || 0,
      pending: payload.pending || 0,
      note: payload.note || '',
      mode: payload.mode || ''
    };
    var key = [
      data.revision, data.generated, data.items.length, data.note,
      data.running ? '1' : '0', data.complete ? '1' : '0'
    ].join('|');
    if (forceRender || lastKey === null || key !== lastKey) {
      lastKey = key;
      renderAll();
    } else {
      renderVerdict();
    }
    if (stateError) stateError.hidden = true;
    document.body.dataset.live = '1';
  }

  function refresh(forceRender) {
    return fetch('/api/digest', { cache: 'no-store' })
      .then(function (response) {
        if (!response.ok) throw new Error('status ' + response.status);
        return response.json();
      })
      .then(function (payload) {
        applyPayload(payload, forceRender);
      })
      .catch(function () {
        renderError();
      });
  }

  // The run controller already polls during a run; reuse its payload.
  document.addEventListener('maillens:digest', function (event) {
    if (!event.detail) return;
    try {
      applyPayload(event.detail, false);
    } catch (error) { /* malformed payload is ignored */ }
  });

  document.addEventListener('maillens:run-complete', function () {
    refresh(true);
    if (window.MailLensUsage) window.MailLensUsage.refresh();
  });

  if (filters) {
    filters.addEventListener('click', function (event) {
      var button = event.target.closest('[data-filter]');
      if (!button) return;
      state.filter = button.getAttribute('data-filter');
      saveView();
      renderFilters();
      renderList();
    });
  }

  if (sortSelect) {
    sortSelect.addEventListener('change', function (event) {
      state.sort = event.target.value;
      saveView();
      renderList();
    });
  }

  if (historySort) {
    historySort.addEventListener('click', function (event) {
      var button = event.target.closest('[data-hsort]');
      if (!button) return;
      state.hsort = button.getAttribute('data-hsort');
      saveView();
      renderHistory();
    });
  }

  if (searchInput) {
    searchInput.addEventListener('input', function () {
      renderList();
    });
  }

  if (resetFilter) {
    resetFilter.addEventListener('click', function () {
      state.filter = 'all';
      if (searchInput) searchInput.value = '';
      saveView();
      renderFilters();
      renderList();
    });
  }

  if (retryButton) {
    retryButton.addEventListener('click', function () { refresh(true); });
  }

  if (list) {
    list.addEventListener('click', function (event) {
      var detail = event.target.closest('.entry-detail');
      if (detail) {
        event.preventDefault();
        openDetail(detail.closest('.entry'));
        return;
      }
      var button = event.target.closest('.entry-read');
      if (button) {
        event.preventDefault();
        markRead(button);
        return;
      }
      // In grid view the summary is hidden, so a tap on the card opens the
      // same description sheet. Links and buttons keep their own action.
      if (document.body.getAttribute('data-view') !== 'grid') return;
      if (event.target.closest('a, button')) return;
      var card = event.target.closest('.entry');
      if (card) openDetail(card);
    });
  }

  if (detailClose) detailClose.addEventListener('click', closeDetail);
  if (detailSheet) {
    detailSheet.addEventListener('click', function (event) {
      if (event.target === detailSheet) closeDetail();
    });
  }
  if (detailRead) {
    detailRead.addEventListener('click', function () {
      var uid = detailRead.getAttribute('data-uid');
      closeDetail();
      if (uid) markRead(detailRead);
    });
  }

  async function markRead(button) {
    var uid = button.getAttribute('data-uid');
    var card = button.closest('.entry');
    button.disabled = true;
    try {
      var response = await fetch('/api/mark', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ uid: uid, account_id: currentAccount(), revision: data.revision })
      });
      var payload = {};
      try { payload = await response.json(); } catch (parseError) { payload = {}; }
      if (response.status === 409) {
        if (payload.status === 'stale' || payload.status === 'stale-validity') {
          toast('Список обновился. Показываю актуальные письма.');
          await refresh(true);
          return;
        }
        toast('Идёт сбор дайджеста, попробуйте через минуту.');
        button.disabled = false;
        return;
      }
      if (!response.ok) throw new Error('status ' + response.status);
      var item = data.items.filter(function (entry) { return entry.uid === uid; })[0];
      if (item) toast('«' + shorten(item.subject, 40) + '» — в истории');
      if (card) card.remove();
      await refresh(true);
    } catch (error) {
      toast('Не удалось пометить письмо. Попробуйте ещё раз.');
      button.disabled = false;
    }
  }

  var readAllArmed = false;
  var readAllBusy = false;
  var readAllTimer = null;
  // The confirmation fixes the exact selection and its revision when it is
  // shown, so a refresh or a filter change cannot silently alter what the
  // second click sends.
  var readAllUIDs = [];
  var readAllRevision = 0;
  // The guard swallows the second click of a double click. The label changes
  // at once, but the button can confirm the action only after this short
  // pause; requests in flight keep it disabled through updateReadAll.
  var readAllGuarded = false;
  var readAllGuardTimer = null;
  var READ_ALL_GUARD_MS = 600;

  function disarmReadAll() {
    readAllArmed = false;
    readAllUIDs = [];
    readAllRevision = 0;
    readAllGuarded = false;
    if (readAllTimer !== null) {
      clearTimeout(readAllTimer);
      readAllTimer = null;
    }
    if (readAllGuardTimer !== null) {
      clearTimeout(readAllGuardTimer);
      readAllGuardTimer = null;
    }
    updateReadAll();
  }

  if (readAllButton) {
    readAllButton.addEventListener('click', async function (event) {
      if (!readAllArmed) {
        var targets = actionableItems();
        if (!targets.length) {
          toast('В этом фильтре нечего убирать.');
          return;
        }
        readAllArmed = true;
        readAllGuarded = true;
        readAllUIDs = targets.map(function (item) { return item.uid; });
        readAllRevision = data.revision;
        readAllLabel.textContent = 'Точно убрать ' + readAllUIDs.length + filterSuffix() + '?';
        updateReadAll();
        readAllGuardTimer = setTimeout(function () {
          readAllGuardTimer = null;
          readAllGuarded = false;
          updateReadAll();
        }, READ_ALL_GUARD_MS);
        readAllTimer = setTimeout(disarmReadAll, 5000);
        return;
      }
      // The second click of a double click must not confirm the action. The
      // pause above already covers the usual interval; detail > 1 also covers
      // a slower OS double-click setting and keyboard repeats.
      if (event && event.detail > 1) return;
      var uids = readAllUIDs.slice();
      var revision = readAllRevision;
      readAllBusy = true;
      disarmReadAll();
      if (!uids.length) {
        readAllBusy = false;
        updateReadAll();
        return;
      }
      var totals = { marked: 0, already: 0, skipped: 0, failed: 0 };
      var chunkSize = 400;
      // A fragment that cannot be marked stops the whole selection only when
      // the mailbox was renumbered (stale-validity): every other UID is then
      // invalid too. Other failures are counted and the next fragment goes on.
      var stop = false;
      try {
        for (var start = 0; start < uids.length && !stop; start += chunkSize) {
          var part = uids.slice(start, start + chunkSize);
          // A stale revision means the digest moved on, not that these
          // letters became unmarkable. Refresh and retry the same fragment
          // once; advancing the loop here would silently skip up to 400
          // letters. A second 409 or any other error counts one failed
          // fragment, and the remaining parts still get their own request.
          for (var attempt = 0; attempt < 2; attempt += 1) {
            try {
              var chunkResponse = await fetch('/api/mark-all', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({
                  uids: part,
                  revision: revision,
                  account_id: currentAccount()
                })
              });
              var chunkPayload = {};
              try { chunkPayload = await chunkResponse.json(); } catch (parseError) { chunkPayload = {}; }
              if (chunkResponse.status === 409) {
                if (chunkPayload.status === 'stale' && attempt === 0) {
                  toast('Список обновился. Показываю актуальные письма.');
                  await refresh(true);
                  revision = data.revision;
                  continue;
                }
                totals.failed += 1;
                if (chunkPayload.status === 'stale' || chunkPayload.status === 'stale-validity') {
                  toast('Список обновился. Показываю актуальные письма.');
                  await refresh(true);
                  revision = data.revision;
                  if (chunkPayload.status === 'stale-validity') stop = true;
                }
                break;
              }
              if (!chunkResponse.ok) {
                totals.failed += 1;
                break;
              }
              totals.marked += chunkPayload.marked || 0;
              totals.already += chunkPayload.already || 0;
              totals.skipped += chunkPayload.skipped || 0;
              if (typeof chunkPayload.revision === 'number' && chunkPayload.revision > 0) {
                revision = chunkPayload.revision;
              }
              break;
            } catch (chunkError) {
              // One failed part must not cancel the rest of the selection.
              totals.failed += 1;
              break;
            }
          }
        }
        var message = 'Убрано ' + totals.marked;
        if (totals.already) message += ', уже было ' + totals.already;
        if (totals.skipped) message += ', пропущено ' + totals.skipped;
        if (totals.failed) message += ', частей с ошибкой ' + totals.failed;
        toast(message + '.');
        await refresh(true);
      } catch (error) {
        toast('Не удалось убрать письма. Попробуйте ещё раз.');
      } finally {
        readAllBusy = false;
        updateReadAll();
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

  // A hidden tab does not need eight-second polls; returning refreshes now.
  document.addEventListener('visibilitychange', function () {
    if (document.visibilityState === 'visible') {
      refresh(true);
      startPolling();
    } else {
      stopPolling();
    }
  });

  // The server already rendered the first payload: refresh replaces it with
  // the same markup instead of blanking the page before the fetch resolves.
  refresh(true);
  startPolling();


  // Mobile Gmail workaround: the Gmail app cannot open a message from the
  // public IMAP-derived URL. On a phone the link opens a sheet first: the
  // sheet shows the subject and copies the full search query into Gmail
  // search, which finds the message even when the direct fragment fails.
  // The direct link stays available below. The query lives in a JS variable;
  // no hidden focusable field is kept in the sheet.
  var mailOpenSheet = document.getElementById('mailOpenSheet');
  var mailOpenSubjectBox = document.getElementById('mailOpenSubjectBox');
  var mailOpenCopyBtn = document.getElementById('mailOpenCopyBtn');
  var mailCopyCard = document.querySelector('.mail-copy-card');
  var mailOpenLink = document.getElementById('mailOpenLink');
  var mailOpenStatus = document.getElementById('mailOpenStatus');
  var mailOpenClose = document.getElementById('mailOpenClose');
  var mailOpenQueryText = '';

  function isMobileMail() {
    return window.matchMedia('(max-width: 900px)').matches || (navigator.maxTouchPoints > 0 && window.matchMedia('(pointer: coarse)').matches);
  }

  function openMailSheet(query, subject, href) {
    if (!mailOpenSheet) return false;
    mailOpenQueryText = query || '';
    if (mailOpenSubjectBox) mailOpenSubjectBox.textContent = subject || query || '';
    if (mailOpenLink) mailOpenLink.href = safeLink(href) === '#' ? 'https://mail.google.com/mail/' : href;
    if (mailOpenStatus) { mailOpenStatus.textContent = ''; mailOpenStatus.dataset.state = ''; }
    if (typeof mailOpenSheet.showModal === 'function') {
      mailOpenSheet.showModal();
    } else {
      mailOpenSheet.setAttribute('open', '');
    }
    if (mailOpenCopyBtn) mailOpenCopyBtn.focus({ preventScroll: true });
    return true;
  }

  function closeMailSheet() {
    if (!mailOpenSheet) return;
    if (typeof mailOpenSheet.close === 'function' && mailOpenSheet.open) {
      mailOpenSheet.close();
    } else {
      mailOpenSheet.removeAttribute('open');
    }
  }

  if (mailOpenClose) {
    mailOpenClose.addEventListener('click', closeMailSheet);
  }
  if (mailOpenSheet) {
    mailOpenSheet.addEventListener('click', function (event) {
      if (event.target === mailOpenSheet) closeMailSheet();
    });
  }
  async function copyMailQuery() {
    var text = mailOpenQueryText;
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      if (mailOpenStatus) {
        mailOpenStatus.textContent = 'Запрос скопирован.';
        mailOpenStatus.dataset.state = 'ok';
      }
    } catch (error) {
      // Clipboard API unavailable: select the query in a throwaway field so
      // the user can copy it manually with the browser's own command.
      var tmp = document.createElement('textarea');
      tmp.value = text;
      tmp.setAttribute('readonly', '');
      tmp.style.position = 'absolute';
      tmp.style.left = '-9999px';
      document.body.appendChild(tmp);
      tmp.focus();
      tmp.select();
      if (mailOpenStatus) {
        mailOpenStatus.textContent = 'Не удалось скопировать автоматически. Запрос выделен — скопируйте вручную.';
        mailOpenStatus.dataset.state = 'error';
      }
    }
  }

  // The whole card is the copy target, so a tap that misses the small button
  // still copies. The button click bubbles here, keeping writes at one.
  if (mailCopyCard) {
    mailCopyCard.addEventListener('click', copyMailQuery);
  }

  document.addEventListener('click', function (event) {
    var link = event.target.closest('.entry-gmail');
    if (!link) return;
    if (mailOpenSheet && mailOpenSheet.contains(link)) return;
    if (!isMobileMail()) return;
    var subject = (link.getAttribute('data-subject') || '').trim();
    if (!subject) {
      var card = link.closest('.entry, .history-entry, tr');
      if (card) {
        var title = card.querySelector('.entry-title, .history-subject');
        if (title) subject = title.textContent.trim();
      }
    }
    if (!subject && link.getAttribute('aria-label')) {
      subject = link.getAttribute('aria-label').replace(/^Открыть в Gmail:\s*/i, '').trim();
    }
    if (!subject) {
      var detailTitle = document.getElementById('detailTitle');
      var detailSheet = document.getElementById('detailSheet');
      if (detailTitle && detailSheet && detailSheet.open) {
        subject = detailTitle.textContent.trim();
      }
    }
    var query = link.getAttribute('data-search') || '';
    var querySubject = subject === '(без темы)' ? '' : subject;
    if (!query && querySubject) {
      query = 'subject:("' + querySubject.replace(/\\/g, '\\\\').replace(/"/g, '\\"') + '")';
    }
    if (!query) return;
    event.preventDefault();
    openMailSheet(query, querySubject, link.href);
  });

})();
