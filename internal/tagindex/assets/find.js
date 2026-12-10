// Filo tag index: the find page's script (docs/design.md, Tag index pages, "The find page"). It reads the page's
// data (written by Filo as JSON) and never makes a request. Names and tags are untrusted: the page is built with
// createElement and textContent only, and links are used exactly as Filo wrote them.
(function () {
  'use strict';

  // ---- The logic: plain functions over the data, tested with node --test (testdata/find_test.js). ----

  // prepare turns the page's data into the model the other functions use: each file with its name and directory in
  // lower case for the search and its cover (its first and last day and how it is shown, or null), each tag with its key, value, label (key:value, or the value of a bare tag) and its
  // label in lower case for the suggestions and the address, and each key's type (its definition's, if it has one).
  function prepare(data) {
    const tags = data.tags.map(function (t, i) {
      const label = t.k === '' ? t.v : t.k + ':' + t.v;
      return { id: i, key: t.k, value: t.v, label: label, lower: label.toLowerCase(), page: t.p };
    });
    const files = data.files.map(function (f, i) {
      return {
        id: i, name: f.n, dir: f.d, href: f.h, date: f.t, tags: f.g,
        cover: f.c ? { from: f.c.f, to: f.c.t, shown: f.c.s } : null,
        lowerName: f.n.toLowerCase(), lowerDir: f.d.toLowerCase(),
      };
    });
    return { title: data.title, browse: data.browse, tags: tags, files: files, types: data.types };
  }

  // emptyState is no tag, no directory, no search and no cover (covers: the WHEN or word chosen, as typed, or ''). A
  // state may also carry now, the Date that today stands for (the tests set it; the page leaves it to the clock).
  function emptyState() {
    return { tags: [], dir: '', q: '', covers: '' };
  }

  // The dates a file covers (docs/design/covers.md), read as filo find --covers reads them (internal/covers): a day
  // 2026-10-03, a month 2026-10 or a year 2026, or two of them joined by .., either end left open but not both. An
  // open end is the day Filo stores for one, so an overlap is plain comparisons of YYYY-MM-DD.
  const OPEN_START = '0001-01-01';
  const OPEN_END = '9999-12-31';

  function pad(n, width) {
    return String(n).padStart(width, '0');
  }

  // span reads one day, month or year as its first and last day, or null. A year is 1000 to 9998, so no date read is
  // ever an open end's.
  function span(s) {
    const m = /^(\d{4})(?:-(\d{2})(?:-(\d{2}))?)?$/.exec(s);
    if (!m) {
      return null;
    }
    const y = Number(m[1]);
    if (y < 1000 || y > 9998) {
      return null;
    }
    const ymd = function (mo, d) { return pad(y, 4) + '-' + pad(mo, 2) + '-' + pad(d, 2); };
    const days = function (mo) { return new Date(Date.UTC(y, mo, 0)).getUTCDate(); };
    if (m[2] === undefined) {
      return { from: ymd(1, 1), to: ymd(12, 31) };
    }
    const mo = Number(m[2]);
    if (mo < 1 || mo > 12) {
      return null;
    }
    if (m[3] === undefined) {
      return { from: ymd(mo, 1), to: ymd(mo, days(mo)) };
    }
    const d = Number(m[3]);
    if (d < 1 || d > days(mo)) {
      return null;
    }
    return { from: ymd(mo, d), to: ymd(mo, d) };
  }

  // parseCover reads a typed WHEN as { from, to }, or null for anything that is not one: nothing typed, a range
  // with no end at all, one that ends before it starts, or a date in another spelling (nothing is guessed).
  function parseCover(text) {
    const s = text.trim();
    const dots = s.indexOf('..');
    if (dots < 0) {
      return s === '' ? null : span(s);
    }
    const start = s.slice(0, dots).trim();
    const end = s.slice(dots + 2).trim();
    if (start === '' && end === '') {
      return null;
    }
    const c = { from: OPEN_START, to: OPEN_END };
    if (start !== '') {
      const a = span(start);
      if (!a) {
        return null;
      }
      c.from = a.from;
    }
    if (end !== '') {
      const b = span(end);
      if (!b) {
        return null;
      }
      c.to = b.to;
    }
    return c.from <= c.to ? c : null;
  }

  // The words the Covers box takes beside a WHEN, as filo find --covers does (internal/find): the covers that include
  // today (the local date), whether they end or not; those with no end (an open start has an end); no cover at all.
  const TODAY = 'today';
  const OPEN = 'open';
  const NONE = 'none';

  // parseCoverSearch reads what the Covers box was given as { word, from, to }: a word matched as written, lower
  // case (today with now's local date as from and to; open and none with no dates), or a WHEN as parseCover reads
  // it, with word ''. Anything else is null.
  function parseCoverSearch(text, now) {
    const s = text.trim();
    if (s === OPEN || s === NONE) {
      return { word: s, from: '', to: '' };
    }
    if (s === TODAY) {
      const day = pad(now.getFullYear(), 4) + '-' + pad(now.getMonth() + 1, 2) + '-' + pad(now.getDate(), 2);
      return { word: s, from: day, to: day };
    }
    const c = parseCover(s);
    return c ? { word: '', from: c.from, to: c.to } : null;
  }

  // coverSearch is the state's search by cover (from parseCoverSearch), or null for none.
  function coverSearch(state) {
    return parseCoverSearch(state.covers, state.now || new Date());
  }

  // covered reports whether file is one the search by cover c finds: for none, a file with no cover; for open, a
  // cover with no end; otherwise a cover that shares at least one day with c's dates, open ends reaching as far as
  // they go. With no c, every file is.
  function covered(file, c) {
    if (!c) {
      return true;
    }
    if (c.word === NONE) {
      return file.cover === null;
    }
    if (file.cover === null) {
      return false;
    }
    if (c.word === OPEN) {
      return file.cover.to === OPEN_END;
    }
    return file.cover.from <= c.to && c.from <= file.cover.to;
  }

  // groups are the selected tags as the conditions a file must meet: one group per key, whose values match either
  // way, and one group per bare tag.
  function groups(model, state) {
    const byKey = new Map();
    const out = [];
    for (const id of state.tags) {
      const t = model.tags[id];
      if (t.key === '') {
        out.push({ key: null, ids: [id] });
        continue;
      }
      let g = byKey.get(t.key);
      if (!g) {
        g = { key: t.key, ids: [] };
        byKey.set(t.key, g);
        out.push(g);
      }
      g.ids.push(id);
    }
    return out;
  }

  function inDir(file, dir) {
    return dir === '' || file.dir === dir || file.dir.startsWith(dir + '/');
  }

  // words are the search's words, in lower case: a file matches when each is in its name or directory.
  function words(q) {
    return q.toLowerCase().split(/\s+/).filter(function (w) { return w !== ''; });
  }

  function searched(file, ws) {
    for (const w of ws) {
      if (!file.lowerName.includes(w) && !file.lowerDir.includes(w)) {
        return false;
      }
    }
    return true;
  }

  // meets reports whether file meets every group but skip (a key, to count that key's values as if none of them
  // were selected; undefined to skip none).
  function meets(file, gs, skip) {
    for (const g of gs) {
      if (skip !== undefined && g.key === skip) {
        continue;
      }
      if (!g.ids.some(function (id) { return file.tags.includes(id); })) {
        return false;
      }
    }
    return true;
  }

  // matches are the files the state selects, in the data's order (newest first).
  function matches(model, state) {
    const gs = groups(model, state);
    const ws = words(state.q);
    const c = coverSearch(state);
    return model.files.filter(function (f) {
      return inDir(f, state.dir) && searched(f, ws) && covered(f, c) && meets(f, gs);
    });
  }

  // facets are the tags to offer, by key (the bare tags last, key ''): each tag found among the files the state
  // would select were its own key's values not selected (so another value of a selected key can still be added),
  // with how many of those files have it; most files first, then by label. Selected tags are left out: they are
  // chips. A key with no tag to offer is left out.
  function facets(model, state) {
    const gs = groups(model, state);
    const ws = words(state.q);
    const c = coverSearch(state);
    const base = model.files.filter(function (f) { return inDir(f, state.dir) && searched(f, ws) && covered(f, c); });
    const counts = new Map();
    for (const f of base) {
      const own = new Map(); // key -> whether the file meets the groups skipping that key
      for (const id of f.tags) {
        const t = model.tags[id];
        const skip = t.key === '' ? undefined : t.key;
        const k = t.key === '' ? '' : t.key;
        if (!own.has(k)) {
          own.set(k, meets(f, gs, skip));
        }
        if (own.get(k)) {
          counts.set(id, (counts.get(id) || 0) + 1);
        }
      }
    }
    const byKey = new Map();
    for (const [id, n] of counts) {
      if (state.tags.includes(id)) {
        continue;
      }
      const t = model.tags[id];
      if (!byKey.has(t.key)) {
        byKey.set(t.key, []);
      }
      byKey.get(t.key).push({ id: id, label: t.label, value: t.value, count: n });
    }
    const keys = Array.from(byKey.keys()).sort(function (a, b) {
      if (a === '' || b === '') {
        return a === '' ? 1 : -1;
      }
      return a < b ? -1 : a > b ? 1 : 0;
    });
    return keys.map(function (k) {
      const values = byKey.get(k).sort(function (a, b) {
        return b.count - a.count || (a.label < b.label ? -1 : a.label > b.label ? 1 : 0);
      });
      return { key: k, values: values };
    });
  }

  // suggest are the tags to offer for text typed in the box: those whose label holds it (ignoring case), among the
  // facets, most files first, at most limit.
  function suggest(model, state, text, limit) {
    const w = text.trim().toLowerCase();
    if (w === '') {
      return [];
    }
    const out = [];
    for (const k of facets(model, state)) {
      for (const v of k.values) {
        if (model.tags[v.id].lower.includes(w)) {
          out.push(v);
        }
      }
    }
    out.sort(function (a, b) {
      return b.count - a.count || (a.label < b.label ? -1 : a.label > b.label ? 1 : 0);
    });
    return out.slice(0, limit);
  }

  // searchable says whether a key opens to a search box for its values rather than to the values themselves: a date
  // or a string key, whose values are one a file (an invoice number, a date), too many to list.
  function searchable(model, key) {
    const t = Object.prototype.hasOwnProperty.call(model.types, key) ? model.types[key] : '';
    return t === 'date' || t === 'string';
  }

  // keyValues are the values of a key's facet (from facets) to offer for text typed in its search box: those holding
  // it, ignoring case; a date key's newest first, any other key's most files first; at most limit. Nothing is
  // offered before something is typed.
  function keyValues(model, facet, text, limit) {
    const w = text.trim().toLowerCase();
    if (w === '') {
      return [];
    }
    const out = facet.values.filter(function (v) { return v.value.toLowerCase().includes(w); });
    if (model.types[facet.key] === 'date') {
      out.sort(function (a, b) { return a.value < b.value ? 1 : a.value > b.value ? -1 : 0; });
    }
    return out.slice(0, limit);
  }

  // subdirs are the directories directly under the state's directory holding files the tags, search and cover
  // select, with how many, by name.
  function subdirs(model, state) {
    const gs = groups(model, state);
    const ws = words(state.q);
    const c = coverSearch(state);
    const prefix = state.dir === '' ? '' : state.dir + '/';
    const counts = new Map();
    for (const f of model.files) {
      if (f.dir === state.dir || !f.dir.startsWith(prefix) || f.dir === '' || !searched(f, ws) || !covered(f, c) ||
        !meets(f, gs)) {
        continue;
      }
      const name = f.dir.slice(prefix.length).split('/')[0];
      counts.set(name, (counts.get(name) || 0) + 1);
    }
    return Array.from(counts.keys()).sort().map(function (name) {
      return { name: name, dir: prefix + name, count: counts.get(name) };
    });
  }

  // parseAddress reads the state from the page address's fragment (#tag=type%3Abill&dir=received&q=gas&covers=2026-03).
  // It is only compared with the data: a tag the index does not have (ignoring case) is ignored, and so is a
  // directory no file is in, and a cover that does not read as one (nor as a word).
  function parseAddress(model, hash) {
    const state = emptyState();
    const params = new URLSearchParams(hash.replace(/^#/, ''));
    for (const label of params.getAll('tag')) {
      const lower = label.toLowerCase();
      const t = model.tags.find(function (x) { return x.lower === lower; });
      if (t && !state.tags.includes(t.id)) {
        state.tags.push(t.id);
      }
    }
    const dir = params.get('dir') || '';
    if (dir !== '' && model.files.some(function (f) { return inDir(f, dir); })) {
      state.dir = dir;
    }
    state.q = params.get('q') || '';
    const when = (params.get('covers') || '').trim();
    if (parseCoverSearch(when, new Date())) {
      state.covers = when;
    }
    return state;
  }

  // formatAddress is the fragment for a state ("" for the empty state).
  function formatAddress(model, state) {
    const params = new URLSearchParams();
    for (const id of state.tags) {
      params.append('tag', model.tags[id].label);
    }
    if (state.dir !== '') {
      params.set('dir', state.dir);
    }
    if (state.q !== '') {
      params.set('q', state.q);
    }
    if (state.covers !== '') {
      params.set('covers', state.covers);
    }
    const s = params.toString();
    return s === '' ? '' : '#' + s;
  }

  // previewKind is how a file is previewed, by its extension (ignoring case): 'image', 'video' or 'audio' in the
  // page, 'pdf' in the browser's own PDF viewer, 'frame' (a text file) in a frame with every script switched off, or
  // '' for no preview.
  const kinds = {
    jpg: 'image', jpeg: 'image', png: 'image', gif: 'image', webp: 'image', heic: 'image',
    mp4: 'video', mov: 'video', webm: 'video',
    mp3: 'audio', m4a: 'audio', ogg: 'audio', wav: 'audio',
    pdf: 'pdf', txt: 'frame', md: 'frame', csv: 'frame',
  };
  function previewKind(name) {
    const dot = name.lastIndexOf('.');
    if (dot <= 0) {
      return '';
    }
    const ext = name.slice(dot + 1).toLowerCase();
    return Object.prototype.hasOwnProperty.call(kinds, ext) ? kinds[ext] : '';
  }

  const Find = {
    prepare: prepare, emptyState: emptyState, parseCover: parseCover, parseCoverSearch: parseCoverSearch,
    matches: matches, facets: facets,
    suggest: suggest, searchable: searchable, keyValues: keyValues, subdirs: subdirs, parseAddress: parseAddress,
    formatAddress: formatAddress, previewKind: previewKind,
  };

  if (typeof module === 'object' && module.exports) {
    module.exports = Find;
    return;
  }

  // ---- The page: built from the logic's answers with createElement and textContent only. ----

  const PAGE = 200; // results shown at a time
  const KEY_VALUES = 20; // values a key's search box offers at a time

  function el(tag, cls, text) {
    const e = document.createElement(tag);
    if (cls) {
      e.className = cls;
    }
    if (text !== undefined) {
      e.textContent = text;
    }
    return e;
  }

  function plural(n, one, many) {
    return n === 1 ? '1 ' + one : n + ' ' + many;
  }

  function start() {
    const model = prepare(JSON.parse(document.getElementById('data').textContent));
    const $ = function (id) { return document.getElementById(id); };
    const box = $('q');
    const coversBox = $('covers');
    let state = parseAddress(model, location.hash);
    let shown = PAGE;
    let written = location.hash;
    const open = new Set(); // keys whose values are shown
    const typed = new Map(); // key -> the text in its search box
    box.value = state.q;

    function update(change) {
      change();
      shown = PAGE;
      const hash = formatAddress(model, state);
      if (hash !== written) {
        written = hash;
        try {
          history.replaceState(null, '', hash === '' ? location.pathname + location.search : hash);
        } catch (e) {
          location.replace(hash === '' ? '#' : hash);
        }
      }
      draw();
    }

    function addTag(id) {
      update(function () {
        if (!state.tags.includes(id)) {
          state.tags = state.tags.concat([id]);
        }
      });
    }

    function tagButton(id, cls, label, count) {
      const b = el('button', cls);
      b.type = 'button';
      b.appendChild(el('span', 'name', label));
      if (count !== undefined) {
        b.appendChild(el('span', 'count', String(count)));
      }
      b.addEventListener('click', function () { addTag(id); });
      return b;
    }

    function drawSuggest() {
      const list = $('suggest');
      list.replaceChildren();
      // The tags are suggested among the files the rest of the selection gives, not only those whose names hold
      // the typed text: that text is what the tag is being looked for by.
      const unsearched = { tags: state.tags, dir: state.dir, q: '', covers: state.covers };
      const found = document.activeElement === box ? suggest(model, unsearched, box.value, 8) : [];
      for (const v of found) {
        const li = el('li');
        const b = tagButton(v.id, '', v.label, plural(v.count, 'file', 'files'));
        b.addEventListener('mousedown', function (e) { e.preventDefault(); }); // keep the box focused
        b.addEventListener('click', function () {
          box.value = '';
          update(function () { state.q = ''; });
          box.focus();
        });
        li.appendChild(b);
        list.appendChild(li);
      }
      list.hidden = found.length === 0;
    }

    function drawChips() {
      const chips = $('chips');
      chips.replaceChildren();
      for (const id of state.tags) {
        const t = model.tags[id];
        const b = el('button', 'chip', t.key === '' ? t.value : t.key + ': ' + t.value);
        b.type = 'button';
        b.setAttribute('aria-label', 'Remove ' + t.label);
        b.addEventListener('click', function () {
          update(function () { state.tags = state.tags.filter(function (x) { return x !== id; }); });
        });
        chips.appendChild(b);
      }
      if (state.dir !== '') {
        const b = el('button', 'chip', 'in ' + state.dir);
        b.type = 'button';
        b.setAttribute('aria-label', 'Remove the directory ' + state.dir);
        b.addEventListener('click', function () { update(function () { state.dir = ''; }); });
        chips.appendChild(b);
      }
      if (state.covers !== '') {
        const b = el('button', 'chip', 'covers ' + state.covers);
        b.type = 'button';
        b.setAttribute('aria-label', 'Remove covers ' + state.covers);
        b.addEventListener('click', function () { update(function () { state.covers = ''; }); });
        chips.appendChild(b);
      }
    }

    function drawDirs() {
      const crumbs = $('crumbs');
      crumbs.replaceChildren();
      const parts = state.dir === '' ? [] : state.dir.split('/');
      const go = function (dir) { return function () { update(function () { state.dir = dir; }); }; };
      const top = el('button', '', model.title);
      top.type = 'button';
      top.addEventListener('click', go(''));
      crumbs.appendChild(top);
      parts.forEach(function (p, i) {
        crumbs.appendChild(el('span', 'sep', '›'));
        const b = el('button', '', p);
        b.type = 'button';
        b.addEventListener('click', go(parts.slice(0, i + 1).join('/')));
        crumbs.appendChild(b);
      });
      const list = $('subdirs');
      list.replaceChildren();
      for (const d of subdirs(model, state)) {
        const li = el('li');
        const b = el('button');
        b.type = 'button';
        b.appendChild(el('span', 'name', d.name + '/'));
        b.appendChild(el('span', 'count', plural(d.count, 'file', 'files')));
        b.addEventListener('click', go(d.dir));
        li.appendChild(b);
        list.appendChild(li);
      }
    }

    function drawKeys() {
      const keys = $('keys');
      keys.replaceChildren();
      for (const k of facets(model, state)) {
        const d = el('details');
        d.open = open.has(k.key);
        d.addEventListener('toggle', function () {
          if (d.open) {
            open.add(k.key);
          } else {
            open.delete(k.key);
          }
        });
        const s = el('summary', '', k.key === '' ? 'other' : k.key);
        s.appendChild(el('span', 'count', plural(k.values.length, k.key === '' ? 'tag' : 'value',
          k.key === '' ? 'tags' : 'values')));
        d.appendChild(s);
        const ul = el('ul', 'rows');
        const row = function (v) {
          const li = el('li');
          li.appendChild(tagButton(v.id, '', k.key === '' ? v.label : v.value, plural(v.count, 'file', 'files')));
          ul.appendChild(li);
        };
        if (searchable(model, k.key)) {
          // A date or string key: a search box offering its values as the person types.
          const input = el('input', 'key-search');
          input.type = 'search';
          input.value = typed.get(k.key) || '';
          input.placeholder = model.types[k.key] === 'date' ? 'Type a date, as 2026-10' : 'Type a value';
          input.setAttribute('aria-label', 'Find a value of ' + k.key);
          input.setAttribute('autocomplete', 'off');
          input.setAttribute('autocapitalize', 'off');
          input.setAttribute('spellcheck', 'false');
          const none = el('p', 'empty', 'No value of ' + k.key + ' holds that.');
          const fill = function () {
            typed.set(k.key, input.value);
            ul.replaceChildren();
            const found = keyValues(model, k, input.value, KEY_VALUES);
            found.forEach(row);
            none.hidden = found.length > 0 || input.value.trim() === '';
          };
          input.addEventListener('input', fill);
          fill();
          d.appendChild(input);
          d.appendChild(ul);
          d.appendChild(none);
        } else {
          k.values.forEach(row);
          d.appendChild(ul);
        }
        keys.appendChild(d);
      }
    }

    function preview(f) {
      const pane = $('preview');
      $('preview-name').textContent = f.name;
      $('preview-open').href = f.href; // worked out by Filo: relative and URL-encoded, used as given
      const body = $('preview-body');
      body.replaceChildren();
      const kind = previewKind(f.name);
      const none = function () { return el('p', 'empty', 'No preview for this file here: open it.'); };
      let shown;
      if (kind === 'image') {
        shown = el('img');
        shown.alt = f.name;
      } else if (kind === 'video' || kind === 'audio') {
        shown = el(kind);
        shown.controls = true;
        shown.preload = 'metadata';
      } else if (kind === 'pdf') {
        // Declared a PDF, so the browser's own viewer shows it and never reads it as a page: a sandboxed frame
        // would be blocked by Chrome's viewer.
        shown = el('embed');
        shown.type = 'application/pdf';
        shown.title = f.name;
      } else if (kind === 'frame') {
        shown = el('iframe');
        shown.setAttribute('sandbox', ''); // no script, ever, from a file shown here
        shown.title = f.name;
      } else {
        shown = none();
      }
      if (kind !== '') {
        // What the browser cannot show (a HEIC picture outside Safari, a video it has no codec for) says so.
        shown.addEventListener('error', function () {
          if (shown.parentNode === body) {
            body.replaceChildren(none());
          }
        });
        shown.src = f.href;
      }
      body.appendChild(shown);
      pane.hidden = false;
      document.body.classList.add('previewing');
      $('preview-close').focus();
    }

    function closePreview() {
      $('preview').hidden = true;
      $('preview-body').replaceChildren(); // stops a video or audio
      document.body.classList.remove('previewing');
    }

    function fileRow(f) {
      const li = el('li');
      const name = el('button', 'file', f.name);
      name.type = 'button';
      name.setAttribute('aria-label', 'Preview ' + f.name);
      name.addEventListener('click', function () { preview(f); });
      li.appendChild(name);
      const meta = el('div', 'meta');
      if (f.dir !== '') {
        meta.appendChild(el('span', 'dir', f.dir));
      }
      meta.appendChild(el('span', 'date', f.date));
      if (f.cover !== null) {
        meta.appendChild(el('span', 'covers', 'covers ' + f.cover.shown));
      }
      li.appendChild(meta);
      const others = f.tags.filter(function (id) { return !state.tags.includes(id); });
      if (others.length > 0) {
        const tagsDiv = el('div', 'tags');
        for (const id of others) {
          tagsDiv.appendChild(tagButton(id, 'tag', model.tags[id].label));
        }
        li.appendChild(tagsDiv);
      }
      return li;
    }

    function drawResults() {
      const found = matches(model, state);
      const total = model.files.length;
      $('counts').textContent = (found.length === total ? plural(total, 'file', 'files') :
        found.length + ' of ' + plural(total, 'file', 'files')) + ' \u00b7 ' + plural(model.tags.length, 'tag', 'tags');
      const list = $('results');
      list.replaceChildren();
      for (const f of found.slice(0, shown)) {
        list.appendChild(fileRow(f));
      }
      $('none').hidden = found.length > 0;
      const more = $('more');
      more.hidden = found.length <= shown;
      more.textContent = 'Show more (' + (found.length - shown) + ' left)';
    }

    function draw() {
      drawSuggest();
      drawChips();
      drawDirs();
      drawKeys();
      drawResults();
    }

    $('preview-close').addEventListener('click', closePreview);
    document.addEventListener('keydown', function (e) {
      if (e.key === 'Escape' && !$('preview').hidden) {
        closePreview();
      }
    });
    box.addEventListener('input', function () { update(function () { state.q = box.value; }); });
    // A cover is chosen when it is entered (Enter, or leaving the box), not at each key: 2026-1 on its way to 2026-10
    // is no cover. One that does not read as one (nor as a word) says how to spell it and changes nothing.
    coversBox.addEventListener('change', function () {
      const when = coversBox.value.trim();
      const ok = when === '' || parseCoverSearch(when, new Date()) !== null;
      $('covers-bad').hidden = ok;
      if (ok && when !== '') {
        coversBox.value = '';
        update(function () { state.covers = when; });
      }
    });
    box.addEventListener('focus', drawSuggest);
    box.addEventListener('blur', drawSuggest);
    $('more').addEventListener('click', function () {
      shown += PAGE;
      drawResults();
    });
    window.addEventListener('hashchange', function () {
      if (location.hash === written || (location.hash === '#' && written === '')) {
        return;
      }
      written = location.hash;
      state = parseAddress(model, location.hash);
      box.value = state.q;
      shown = PAGE;
      draw();
    });
    $('find').hidden = false;
    draw();
  }

  start();
})();
