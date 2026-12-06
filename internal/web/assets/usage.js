/* MailLens — token usage. Reads /api/usage and fills the token blocks.
   The endpoint is optional: a 404 or a network error leaves every placeholder
   at its em dash, so no page breaks on an older server. */
(function () {
  'use strict';

  var ENDPOINT = '/api/usage';
  var DASH = '—';

  function number(value) {
    if (typeof value !== 'number' || !isFinite(value)) return DASH;
    try {
      return new Intl.NumberFormat('ru-RU').format(value);
    } catch (error) {
      return String(value);
    }
  }

  function percent(part, total) {
    if (typeof part !== 'number' || typeof total !== 'number' || total <= 0) return DASH;
    var value = Math.max(0, Math.min(100, (part / total) * 100));
    return value.toFixed(1).replace('.', ',') + '%';
  }

  function duration(ms) {
    if (typeof ms !== 'number' || !isFinite(ms) || ms <= 0) return DASH;
    if (ms < 1000) return Math.round(ms) + ' мс';
    return (ms / 1000).toFixed(1).replace('.', ',') + ' с';
  }

  function clock(value) {
    if (!value) return DASH;
    var date = new Date(value);
    if (isNaN(date.getTime())) return DASH;
    try {
      return new Intl.DateTimeFormat('ru-RU', { hour: '2-digit', minute: '2-digit' }).format(date);
    } catch (error) {
      return DASH;
    }
  }

  // nextRun names the scheduled background check: -1 is disabled, 0 is due.
  function nextRun(seconds) {
    if (typeof seconds !== 'number' || !isFinite(seconds)) return DASH;
    if (seconds < 0) return 'выключена';
    if (seconds === 0) return 'сейчас';
    var minutes = Math.ceil(seconds / 60);
    if (minutes < 60) return 'через ' + minutes + ' мин';
    var hours = Math.floor(minutes / 60);
    var rest = minutes % 60;
    return 'через ' + hours + ' ч' + (rest ? ' ' + rest + ' мин' : '');
  }

  function text(key, value) {
    var nodes = document.querySelectorAll('[data-usage="' + key + '"]');
    for (var i = 0; i < nodes.length; i += 1) {
      nodes[i].textContent = value;
    }
  }

  function width(key, value) {
    var nodes = document.querySelectorAll('[data-usage="' + key + '"]');
    for (var i = 0; i < nodes.length; i += 1) {
      nodes[i].style.width = value;
    }
  }

  // activeProvider prefers the identifier the page already knows (settings),
  // then the server's active flag. The busiest fallback only covers an older
  // endpoint that predates the flag.
  function activeProvider(providers) {
    if (!Array.isArray(providers) || !providers.length) return null;
    var wanted = document.body ? document.body.getAttribute('data-provider') : '';
    if (wanted) {
      for (var i = 0; i < providers.length; i += 1) {
        if (providers[i].id === wanted) return providers[i];
      }
    }
    for (var j = 0; j < providers.length; j += 1) {
      if (providers[j].active) return providers[j];
    }
    var busiest = providers[0];
    providers.forEach(function (provider) {
      if ((provider.tokens || 0) > (busiest.tokens || 0)) busiest = provider;
    });
    return busiest;
  }

  var latest = null;

  function render(data) {
    latest = data;
    var today = data.today || {};
    var limits = data.limits || {};
    var lastRun = data.last_run || {};

    text('tokens', number(today.tokens));
    text('runs', number(today.runs));
    text('emails', number(today.emails));
    text('token-limit', number(limits.tokens));
    text('token-percent', percent(today.tokens, limits.tokens));
    text('next-run', nextRun(data.next_run_seconds));
    text('last-run-time', clock(lastRun.time));
    text('last-run-model', lastRun.model ? String(lastRun.model) : DASH);
    text('last-run-tokens', number(lastRun.tokens));
    text('last-run-duration', duration(lastRun.duration_ms));

    var share = typeof limits.token_percent === 'number'
      ? limits.token_percent
      : (limits.tokens > 0 ? (today.tokens / limits.tokens) * 100 : 0);
    var shareText = typeof share === 'number' && isFinite(share)
      ? Math.max(0, Math.min(100, share)).toFixed(1).replace('.', ',') + '%'
      : DASH;
    width('token-bar', Math.max(0, Math.min(100, share)) + '%');

    if (limits.tokens > 0) {
      text('limit-hint', 'Сегодня ' + number(today.tokens) + ' из ' + number(limits.tokens) +
        ' (' + shareText + '). Считаются токены ответов, входные не учитываются.');
    } else {
      text('limit-hint', 'Дневной лимит токенов не задан.');
    }
    text('last-run-note', lastRun.time
      ? 'Последний прогон — в ' + clock(lastRun.time) + '.'
      : 'Данных о последнем прогоне нет.');

    var provider = activeProvider(data.providers);
    var box = document.getElementById('usage-provider');
    if (!provider) {
      if (box) box.hidden = true;
      return;
    }
    text('provider-name', provider.name ? String(provider.name) : DASH);
    text('provider-model', provider.model ? String(provider.model) : DASH);

    var quota = data.quota || {};
    var quotaLimit = typeof quota.limit === 'number' ? quota.limit : 0;
    var quotaRequests = typeof quota.requests === 'number' ? quota.requests : 0;
    if (quotaLimit > 0) {
      text('provider-quota', number(quotaRequests) + ' / ' + number(quotaLimit));
      text('provider-quota-note', quota.exhausted ? 'лимит исчерпан' : 'запросов сегодня');
      width('provider-bar', Math.max(0, Math.min(100, (quotaRequests / quotaLimit) * 100)) + '%');
    } else {
      text('provider-quota', DASH);
      text('provider-quota-note', 'лимит не задан');
      width('provider-bar', '0%');
    }

    var spend = [
      number(provider.tokens) + ' токенов',
      number(provider.runs) + ' ' + plural(provider.runs || 0, 'прогон', 'прогона', 'прогонов')
    ];
    if (typeof lastRun.duration_ms === 'number' && lastRun.duration_ms > 0) {
      spend.push(duration(lastRun.duration_ms));
    }
    text('provider-spend', spend.join(' · '));
    if (box) box.hidden = false;
  }

  function plural(count, one, few, many) {
    var last = count % 10;
    var lastTwo = count % 100;
    if (last === 1 && lastTwo !== 11) return one;
    if (last >= 2 && last <= 4 && (lastTwo < 10 || lastTwo >= 20)) return few;
    return many;
  }

  function refresh() {
    return fetch(ENDPOINT, { cache: 'no-store' })
      .then(function (response) {
        if (!response.ok) throw new Error('status ' + response.status);
        return response.json();
      })
      .then(render)
      .catch(function () {
        /* keep the server-rendered dashes */
      });
  }

  window.MailLensUsage = {
    refresh: refresh,
    current: function () { return latest; }
  };
  refresh();
})();
