// Tests of the find page's logic (assets/find.js), run with node --test by TestFindScript (find_test.go).
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const path = require('node:path');
const Find = require(path.join(__dirname, '..', 'assets', 'find.js'));

// The data as Filo writes it: tags by key and value, files newest first with their tags' positions and, for some,
// their cover (two days as stored, an open end as 9999-12-31, and the cover's shortest spelling).
const data = {
  title: 'Files',
  browse: '.index/index.html',
  tags: [
    { k: 'sender', v: 'Acme Energy', p: 'sender/acme-energy-1.html' }, // 0
    { k: 'sender', v: 'ZAP', p: 'sender/zap-2.html' }, // 1
    { k: 'type', v: 'bill', p: 'type/bill-3.html' }, // 2
    { k: 'type', v: 'letter', p: 'type/letter-4.html' }, // 3
    { k: '', v: 'urgent', p: '_/urgent-5.html' }, // 4
    { k: '', v: 'paid', p: '_/paid-6.html' }, // 5
  ],
  files: [
    { n: 'gas-oct.pdf', d: 'received/2026/10', h: './received/2026/10/gas-oct.pdf', t: '2026-10-03', g: [0, 2, 4],
      c: { f: '2026-10-01', t: '2026-10-31', s: '2026-10' } },
    { n: 'zap-sep.pdf', d: 'received/2026/09', h: './received/2026/09/zap-sep.pdf', t: '2026-09-12', g: [1, 2, 5] },
    { n: 'gas-sep.pdf', d: 'received/2026/09', h: './received/2026/09/gas-sep.pdf', t: '2026-09-02', g: [0, 2, 5],
      c: { f: '2026-09-01', t: '2026-09-30', s: '2026-09' } },
    { n: 'Welcome Letter.pdf', d: 'received/2025', h: './received/2025/Welcome%20Letter.pdf', t: '2025-01-05', g: [0, 3],
      c: { f: '2025-01-05', t: '9999-12-31', s: '2025-01-05..' } },
    { n: 'notes.txt', d: '', h: './notes.txt', t: '2024-06-30', g: [] },
  ],
  types: { sender: 'string', type: 'list' },
};
const model = Find.prepare(data);
const names = (files) => files.map((f) => f.name);
const state = (s) => Object.assign(Find.emptyState(), s);

test('matches: values of one key match either way, keys and bare tags must all match', () => {
  const cases = [
    { name: 'nothing selected: every file, newest first', s: {},
      want: ['gas-oct.pdf', 'zap-sep.pdf', 'gas-sep.pdf', 'Welcome Letter.pdf', 'notes.txt'] },
    { name: 'one tag', s: { tags: [1] }, want: ['zap-sep.pdf'] },
    { name: 'two values of one key: either', s: { tags: [0, 1] },
      want: ['gas-oct.pdf', 'zap-sep.pdf', 'gas-sep.pdf', 'Welcome Letter.pdf'] },
    { name: 'two keys: both', s: { tags: [0, 3] }, want: ['Welcome Letter.pdf'] },
    { name: 'either sender, and a bill', s: { tags: [0, 1, 2] }, want: ['gas-oct.pdf', 'zap-sep.pdf', 'gas-sep.pdf'] },
    { name: 'two bare tags: both', s: { tags: [4, 5] }, want: [] },
    { name: 'a bare tag and a key', s: { tags: [5, 0] }, want: ['gas-sep.pdf'] },
    { name: 'a directory and those under it', s: { dir: 'received/2026' },
      want: ['gas-oct.pdf', 'zap-sep.pdf', 'gas-sep.pdf'] },
    { name: 'a directory is not a prefix of a name', s: { dir: 'received/202' }, want: [] },
    { name: 'search on the name, ignoring case', s: { q: 'WELCOME' }, want: ['Welcome Letter.pdf'] },
    { name: 'search on the directory', s: { q: '2026/09' }, want: ['zap-sep.pdf', 'gas-sep.pdf'] },
    { name: 'every word must match', s: { q: 'gas  sep' }, want: ['gas-sep.pdf'] },
    { name: 'all together', s: { tags: [0], dir: 'received', q: 'gas' }, want: ['gas-oct.pdf', 'gas-sep.pdf'] },
  ];
  for (const c of cases) {
    assert.deepEqual(names(Find.matches(model, state(c.s))), c.want, c.name);
  }
});

test('parseCover: the spelling of filo find --covers, an open end as Filo stores it, nothing guessed', () => {
  const cases = {
    '2026-10-03': '2026-10-03 2026-10-03',
    '2026-10': '2026-10-01 2026-10-31',
    '2026-02': '2026-02-01 2026-02-28',
    '2028-02': '2028-02-01 2028-02-29',
    '2026': '2026-01-01 2026-12-31',
    ' 2026-04-06..2027-04-05 ': '2026-04-06 2027-04-05',
    '2026-10..2026-12': '2026-10-01 2026-12-31',
    '2026-03-20..': '2026-03-20 9999-12-31',
    '..2026-12-06': '0001-01-01 2026-12-06',
    '2026 .. 2027': '2026-01-01 2027-12-31',
    '2026-10..2026-10': '2026-10-01 2026-10-31',
    // Refused: nothing, no end at all, the end before the start, not a date, another spelling.
    '': null, '  ': null, '..': null, '2026-12-31..2026-01-01': null, '2026-02-30': null, '2026-13': null,
    '2026-00': null, '2026-10-00': null, '0999': null, '9999': null, '10/2026': null, '2026-10-01-2026-10-31': null,
    '2026-1': null, '26': null, '2026..2027..2028': null, '２０２６': null, 'x..2026': null, '2026..x': null,
  };
  for (const [typed, want] of Object.entries(cases)) {
    const c = Find.parseCover(typed);
    assert.equal(c === null ? null : c.from + ' ' + c.to, want, JSON.stringify(typed));
  }
});

test('matches by cover: files whose cover overlaps, open ends reaching as far as they go, never one with none', () => {
  const cases = [
    { covers: '2026-10', want: ['gas-oct.pdf', 'Welcome Letter.pdf'] },
    { covers: '2026-09-30..2026-10-01', want: ['gas-oct.pdf', 'gas-sep.pdf', 'Welcome Letter.pdf'] },
    { covers: '2025-01-04', want: [] },
    { covers: '..2025-01-05', want: ['Welcome Letter.pdf'] },
    { covers: '2026-08', want: ['Welcome Letter.pdf'] },
  ];
  for (const c of cases) {
    assert.deepEqual(names(Find.matches(model, state({ covers: c.covers }))), c.want, c.covers);
  }
  assert.deepEqual(names(Find.matches(model, state({ covers: '2026', tags: [2] }))), ['gas-oct.pdf', 'gas-sep.pdf'],
    'with a tag: both');
  // The cover narrows the counts and the directories as a tag does.
  const view = (fs) => fs.map((k) => k.key + ' ' + k.values.map((v) => v.label + '=' + v.count).join(','));
  assert.deepEqual(view(Find.facets(model, state({ covers: '2026-10' }))), [
    'sender sender:Acme Energy=2',
    'type type:bill=1,type:letter=1',
    ' urgent=1',
  ]);
  assert.deepEqual(Find.subdirs(model, state({ dir: 'received', covers: '2026-09' })).map((d) => d.dir + '=' + d.count),
    ['received/2025=1', 'received/2026=1']);
  assert.deepEqual(Find.suggest(model, state({ covers: '2026-10' }), 'zap', 8), [], 'ZAP sent nothing covering October');
});

test('parseCoverSearch: the words as written, today the local date, any other text a WHEN or nothing', () => {
  // 23:30 local on 2026-12-10: today is that day wherever the phone is, never the UTC date.
  const now = new Date(2026, 11, 10, 23, 30);
  const cases = {
    'today': 'today 2026-12-10 2026-12-10',
    ' open ': 'open  ',
    'none': 'none  ',
    '2026-10': ' 2026-10-01 2026-10-31',
    '2026-03-20..': ' 2026-03-20 9999-12-31',
    // Refused: another case, a misspelling, a word in a range, nothing.
    'Today': null, 'OPEN': null, 'opne': null, 'today..2027': null, 'open..': null, '': null, 'never': null,
  };
  for (const [typed, want] of Object.entries(cases)) {
    const c = Find.parseCoverSearch(typed, now);
    assert.equal(c === null ? null : c.word + ' ' + c.from + ' ' + c.to, want, JSON.stringify(typed));
  }
  assert.equal(Find.parseCoverSearch('today', new Date(2026, 0, 5, 0, 15)).from, '2026-01-05', 'padded');
});

test('matches by word: today with open covers or not, open only with no end, none only with no cover', () => {
  const at = (day) => new Date(day + 'T12:00:00');
  const cases = [
    { covers: 'today', now: '2026-10-15', want: ['gas-oct.pdf', 'Welcome Letter.pdf'] },
    { covers: 'today', now: '2024-12-31', want: [] },
    { covers: 'open', now: '2026-10-15', want: ['Welcome Letter.pdf'] },
    { covers: 'none', now: '2026-10-15', want: ['zap-sep.pdf', 'notes.txt'] },
  ];
  for (const c of cases) {
    assert.deepEqual(names(Find.matches(model, state({ covers: c.covers, now: at(c.now) }))), c.want,
      c.covers + ' on ' + c.now);
  }
  // An open start has an end: only open ends are found by open.
  const starts = Find.prepare(Object.assign({}, data, { files: [
    { n: 'until.pdf', d: '', h: './until.pdf', t: '2026-01-01', g: [], c: { f: '0001-01-01', t: '2026-12-06', s: '..2026-12-06' } },
    { n: 'since.pdf', d: '', h: './since.pdf', t: '2026-01-01', g: [], c: { f: '2026-03-20', t: '9999-12-31', s: '2026-03-20..' } },
  ] }));
  assert.deepEqual(names(Find.matches(starts, state({ covers: 'open' }))), ['since.pdf']);
  // A word narrows the counts and the directories as a date does.
  const view = (fs) => fs.map((k) => k.key + ' ' + k.values.map((v) => v.label + '=' + v.count).join(','));
  assert.deepEqual(view(Find.facets(model, state({ covers: 'none' }))), [
    'sender sender:ZAP=1',
    'type type:bill=1',
    ' paid=1',
  ]);
  assert.deepEqual(Find.subdirs(model, state({ dir: 'received', covers: 'open' })).map((d) => d.dir + '=' + d.count),
    ['received/2025=1']);
});

test('facets: counts narrow, other values of a selected key stay offered, selected tags are left out', () => {
  const view = (fs) => fs.map((k) => k.key + ' ' + k.values.map((v) => v.label + '=' + v.count).join(','));
  assert.deepEqual(view(Find.facets(model, state({}))), [
    'sender sender:Acme Energy=3,sender:ZAP=1',
    'type type:bill=3,type:letter=1',
    ' paid=2,urgent=1',
  ]);
  // sender:ZAP selected: ZAP is a chip; Acme Energy still offered (counted as if no sender were chosen); the other
  // keys counted among ZAP's files.
  assert.deepEqual(view(Find.facets(model, state({ tags: [1] }))), [
    'sender sender:Acme Energy=3',
    'type type:bill=1',
    ' paid=1',
  ]);
  // A search narrows the counts too; a key with nothing left is left out.
  assert.deepEqual(view(Find.facets(model, state({ q: 'welcome' }))), [
    'sender sender:Acme Energy=1',
    'type type:letter=1',
  ]);
});

test('suggest: labels holding the text, among what is offered, most files first, at most the limit', () => {
  const labels = (vs) => vs.map((v) => v.label);
  assert.deepEqual(labels(Find.suggest(model, state({}), 'energy', 8)), ['sender:Acme Energy']);
  // The key is part of the label: typing a key lists its values.
  assert.deepEqual(labels(Find.suggest(model, state({}), 'SENDER', 8)), ['sender:Acme Energy', 'sender:ZAP']);
  assert.deepEqual(labels(Find.suggest(model, state({}), 'E', 8)),
    ['sender:Acme Energy', 'type:bill', 'sender:ZAP', 'type:letter', 'urgent']);
  assert.deepEqual(labels(Find.suggest(model, state({}), 'e', 1)), ['sender:Acme Energy']);
  assert.deepEqual(labels(Find.suggest(model, state({}), '  ', 8)), []);
  assert.deepEqual(labels(Find.suggest(model, state({ tags: [1] }), 'letter', 8)), [], 'ZAP sent no letter');
  assert.deepEqual(labels(Find.suggest(model, state({ tags: [3] }), 'bill', 8)), ['type:bill'],
    'another value of a selected key is still offered');
});

test('searchable and keyValues: a date or string key is searched for its values, a date key newest first', () => {
  assert.equal(Find.searchable(model, 'sender'), true);
  assert.equal(Find.searchable(model, 'type'), false, 'a list key opens to its values');
  assert.equal(Find.searchable(model, ''), false, 'the bare tags');
  assert.equal(Find.searchable(model, 'toString'), false, 'a key with no type, named as an object property');
  const sender = Find.facets(model, state({})).find((k) => k.key === 'sender');
  assert.deepEqual(Find.keyValues(model, sender, '', 20), [], 'nothing before something is typed');
  assert.deepEqual(Find.keyValues(model, sender, ' ENERGY ', 20).map((v) => v.value), ['Acme Energy']);
  const dated = Find.prepare({
    title: 'Files', browse: '', types: { received: 'date' },
    tags: [
      { k: 'received', v: '2026-09-02', p: 'a.html' }, { k: 'received', v: '2026-10-03', p: 'b.html' },
      { k: 'received', v: '2025-10-01', p: 'c.html' },
    ],
    files: [
      { n: 'a', d: '', h: './a', t: '2026-09-02', g: [0] }, { n: 'b', d: '', h: './b', t: '2026-10-03', g: [1] },
      { n: 'c', d: '', h: './c', t: '2025-10-01', g: [2] }, { n: 'd', d: '', h: './d', t: '2026-09-02', g: [0] },
    ],
  });
  const received = Find.facets(dated, state({}))[0];
  assert.deepEqual(Find.keyValues(dated, received, '20', 20).map((v) => v.value),
    ['2026-10-03', '2026-09-02', '2025-10-01'], 'newest first, though 2026-09-02 has more files');
  assert.deepEqual(Find.keyValues(dated, received, '-10', 20).map((v) => v.value), ['2026-10-03', '2025-10-01']);
  assert.deepEqual(Find.keyValues(dated, received, '20', 1).map((v) => v.value), ['2026-10-03'], 'at most limit');
});

test('subdirs: the directories directly under the chosen one holding selected files', () => {
  const view = (ds) => ds.map((d) => d.dir + '=' + d.count);
  assert.deepEqual(view(Find.subdirs(model, state({}))), ['received=4']);
  assert.deepEqual(view(Find.subdirs(model, state({ dir: 'received' }))), ['received/2025=1', 'received/2026=3']);
  assert.deepEqual(view(Find.subdirs(model, state({ dir: 'received', tags: [3] }))), ['received/2025=1']);
  assert.deepEqual(view(Find.subdirs(model, state({ dir: 'received/2026/10' }))), []);
});

test('the address: written and read back; unknown tags and directories ignored; read only as text', () => {
  const s = state({ tags: [0, 2], dir: 'received/2026', q: 'gas & co' });
  const hash = Find.formatAddress(model, s);
  assert.equal(hash, '#tag=sender%3AAcme+Energy&tag=type%3Abill&dir=received%2F2026&q=gas+%26+co');
  assert.deepEqual(Find.parseAddress(model, hash), s);
  assert.equal(Find.formatAddress(model, Find.emptyState()), '');
  assert.deepEqual(Find.parseAddress(model, ''), Find.emptyState());
  // A tag in another case is the tag; one the index lacks, or given twice, counts once or not at all.
  assert.deepEqual(Find.parseAddress(model, '#tag=TYPE:BILL&tag=type:bill&tag=nope:x').tags, [2]);
  assert.equal(Find.parseAddress(model, '#dir=elsewhere').dir, '');
  // Whatever is typed stays text.
  const hostile = Find.parseAddress(model, '#q=%3Cscript%3Ealert(1)%3C%2Fscript%3E');
  assert.equal(hostile.q, '<script>alert(1)</script>');
  assert.deepEqual(names(Find.matches(model, hostile)), []);
  // A cover: written and read back as typed; one that does not read as a cover is ignored.
  const covered = state({ tags: [2], covers: '2026-03..' });
  assert.equal(Find.formatAddress(model, covered), '#tag=type%3Abill&covers=2026-03..');
  assert.deepEqual(Find.parseAddress(model, '#tag=type%3Abill&covers=2026-03..'), covered);
  assert.equal(Find.parseAddress(model, '#covers=%202026%20').covers, '2026', 'trimmed');
  assert.equal(Find.parseAddress(model, '#covers=10%2F2026').covers, '');
  assert.equal(Find.parseAddress(model, '#covers=..').covers, '');
  // A word: written and read back as it is, the page's data unchanged; one in another case is ignored.
  for (const word of ['today', 'open', 'none']) {
    assert.equal(Find.formatAddress(model, state({ covers: word })), '#covers=' + word);
    assert.equal(Find.parseAddress(model, '#covers=' + word).covers, word);
  }
  assert.equal(Find.parseAddress(model, '#covers=Open').covers, '');
});

test('previewKind: by extension, ignoring case; nothing for an unknown one, a hidden file or no extension', () => {
  const cases = {
    'a.JPG': 'image', 'b.heic': 'image', 'c.mov': 'video', 'd.m4a': 'audio', 'e.PDF': 'pdf', 'notes.md': 'frame',
    'f.docx': '', 'README': '', '.pdf': '', 'archive.tar.gz': '', 'x.toString': '', 'y.constructor': '',
  };
  for (const [name, want] of Object.entries(cases)) {
    assert.equal(Find.previewKind(name), want, name);
  }
});

// A fake of the few DOM calls the page makes, enough to run the drawing code in Node and catch mistakes in it. What
// the page looks like is checked by hand in a browser.
function fakeDOM(hash) {
  const byId = new Map();
  function element(tag) {
    const e = {
      tagName: tag, className: '', textContent: '', hidden: false, open: false, type: '', href: '', value: '',
      children: [], listeners: new Map(), attributes: new Map(), parentNode: null,
      appendChild(c) { this.children.push(c); c.parentNode = this; return c; },
      replaceChildren(...cs) {
        for (const c of this.children) { c.parentNode = null; }
        this.children = [];
        for (const c of cs) { this.appendChild(c); }
      },
      addEventListener(type, fn) {
        if (!this.listeners.has(type)) { this.listeners.set(type, []); }
        this.listeners.get(type).push(fn);
      },
      setAttribute(k, v) { this.attributes.set(k, v); },
      focus() { doc.activeElement = this; },
      fire(type) { for (const fn of this.listeners.get(type) || []) { fn({ preventDefault() {} }); } },
      text() { return this.textContent + this.children.map((c) => c.text()).join(' '); },
      all(pred, out = []) {
        if (pred(this)) { out.push(this); }
        for (const c of this.children) { c.all(pred, out); }
        return out;
      },
    };
    return e;
  }
  for (const id of ['q', 'covers', 'covers-bad', 'suggest', 'chips', 'crumbs', 'subdirs', 'keys', 'none', 'results', 'more', 'counts',
    'find', 'data', 'preview', 'preview-name', 'preview-open', 'preview-close', 'preview-body']) {
    byId.set(id, element(id === 'q' || id === 'covers' ? 'input' : 'div'));
  }
  byId.get('data').textContent = JSON.stringify(data);
  const classes = new Set();
  const doc = {
    activeElement: null,
    body: { classList: { add: (c) => classes.add(c), remove: (c) => classes.delete(c) } },
    listeners: new Map(),
    addEventListener(t, fn) { this.listeners.set(t, fn); },
    getElementById: (id) => byId.get(id),
    createElement: element,
  };
  const loc = { hash: hash, pathname: '/x/index.html', search: '', replace(h) { this.hash = h; } };
  const win = { listeners: new Map(), addEventListener(t, fn) { this.listeners.set(t, fn); } };
  const hist = { replaceState(_s, _t, url) { loc.hash = url.startsWith('#') ? url : ''; } };
  return { byId, doc, loc, win, hist, classes };
}

test('the page: drawn from the data, and the box, a suggestion, a chip and the address work', () => {
  const fs = require('node:fs');
  const vm = require('node:vm');
  const src = fs.readFileSync(path.join(__dirname, '..', 'assets', 'find.js'), 'utf8');
  const dom = fakeDOM('#tag=type%3Abill');
  vm.runInNewContext(src, {
    document: dom.doc, location: dom.loc, window: dom.win, history: dom.hist,
    JSON, URLSearchParams, Map, Set, Array, String,
  });
  const $ = (id) => dom.byId.get(id);
  assert.equal($('find').hidden, false, 'the page is shown');
  assert.equal($('counts').textContent, '3 of 5 files \u00b7 6 tags', 'type:bill from the address');
  assert.equal($('results').children.length, 3);
  assert.match($('chips').text(), /type: bill/);
  // Typing in the box searches and suggests.
  $('q').focus();
  $('q').value = 'zap';
  $('q').fire('input');
  assert.equal($('counts').textContent, '1 of 5 files \u00b7 6 tags');
  assert.equal(dom.loc.hash, '#tag=type%3Abill&q=zap');
  const suggested = $('suggest').all((e) => e.tagName === 'button');
  assert.equal($('suggest').hidden, false);
  assert.match(suggested[0].text(), /sender:ZAP/);
  // Tapping the suggestion adds the tag and clears the box.
  suggested[0].fire('click');
  assert.equal($('q').value, '');
  assert.equal($('counts').textContent, '1 of 5 files \u00b7 6 tags');
  assert.equal(dom.loc.hash, '#tag=type%3Abill&tag=sender%3AZAP');
  // Removing a chip; going into a directory.
  $('chips').children[0].fire('click');
  assert.equal(dom.loc.hash, '#tag=sender%3AZAP');
  $('subdirs').all((e) => e.tagName === 'button')[0].fire('click');
  assert.match(dom.loc.hash, /dir=received/);
  // A string key opens to a search box offering its values as the person types; a list key to its values.
  dom.loc.hash = '';
  dom.win.listeners.get('hashchange')();
  const details = $('keys').all((e) => e.tagName === 'details');
  const senderBox = details[0].all((e) => e.tagName === 'input')[0];
  assert.ok(senderBox, 'sender, a string key, has a search box');
  assert.equal(details[0].all((e) => e.tagName === 'button').length, 0, 'no value offered before typing');
  assert.equal(details[1].all((e) => e.tagName === 'input').length, 0, 'type, a list key, has none');
  assert.ok(details[1].all((e) => e.tagName === 'button').length > 0, 'type lists its values');
  senderBox.value = 'xyz';
  senderBox.fire('input');
  assert.equal(details[0].all((e) => e.className === 'empty')[0].hidden, false, 'says no value holds it');
  senderBox.value = 'zap';
  senderBox.fire('input');
  const offered = details[0].all((e) => e.tagName === 'button');
  assert.equal(offered.length, 1);
  assert.match(offered[0].text(), /ZAP/);
  offered[0].fire('click');
  assert.match(dom.loc.hash, /tag=sender%3AZAP/, 'the value offered is added');
  const again = $('keys').all((e) => e.tagName === 'details')[0].all((e) => e.tagName === 'input')[0];
  assert.equal(again.value, 'zap', 'the typed text is kept when the page is drawn again');

  // A result's name previews it: a PDF in the browser's PDF viewer, a .txt in a frame with scripts off; one the
  // browser cannot show says so; Open links to the file; Close (or Escape) empties the pane.
  dom.loc.hash = '';
  dom.win.listeners.get('hashchange')();
  const rows = () => $('results').all((e) => e.tagName === 'button' && e.className === 'file');
  rows()[0].fire('click');
  assert.equal($('preview').hidden, false);
  assert.equal($('preview-name').textContent, 'gas-oct.pdf');
  assert.equal($('preview-open').href, './received/2026/10/gas-oct.pdf');
  const pdf = $('preview-body').children[0];
  assert.equal(pdf.tagName, 'embed');
  assert.equal(pdf.type, 'application/pdf');
  assert.equal(pdf.src, './received/2026/10/gas-oct.pdf');
  pdf.fire('error');
  assert.match($('preview-body').text(), /No preview/);
  assert.ok(dom.classes.has('previewing'));
  $('preview-close').fire('click');
  assert.equal($('preview').hidden, true);
  assert.equal($('preview-body').children.length, 0);
  assert.ok(!dom.classes.has('previewing'));
  rows()[4].fire('click'); // notes.txt
  const frame = $('preview-body').children[0];
  assert.equal(frame.tagName, 'iframe');
  assert.equal(frame.attributes.get('sandbox'), '');
  dom.doc.listeners.get('keydown')({ key: 'Escape' });
  assert.equal($('preview').hidden, true);
  // The address changed by hand (back, a bookmark) is read again.
  dom.loc.hash = '#q=welcome';
  dom.win.listeners.get('hashchange')();
  assert.equal($('counts').textContent, '1 of 5 files \u00b7 6 tags');
  assert.equal($('q').value, 'welcome');
  // A tag no file name holds is still suggested: typing 'acme' finds sender:Acme Energy, though no name holds it.
  dom.loc.hash = '';
  dom.win.listeners.get('hashchange')();
  $('q').focus();
  $('q').value = 'acme';
  $('q').fire('input');
  assert.equal($('counts').textContent, '0 of 5 files \u00b7 6 tags');
  assert.match($('suggest').all((e) => e.tagName === 'button')[0].text(), /sender:Acme Energy/);

  // Covers: a WHEN that does not read as one says so and changes nothing; one that does becomes a chip, kept in the
  // address, and the rows show each file's cover; removing the chip shows every file again.
  dom.loc.hash = '';
  dom.win.listeners.get('hashchange')();
  $('covers').value = '10/2026';
  $('covers').fire('change');
  assert.equal($('covers-bad').hidden, false);
  assert.equal(dom.loc.hash, '');
  $('covers').value = ' 2026-10 ';
  $('covers').fire('change');
  assert.equal($('covers-bad').hidden, true);
  assert.equal($('covers').value, '', 'the box is emptied: the cover is a chip');
  assert.equal(dom.loc.hash, '#covers=2026-10');
  assert.equal($('counts').textContent, '2 of 5 files \u00b7 6 tags');
  assert.match($('chips').text(), /covers 2026-10/);
  const shown = $('results').all((e) => e.className === 'covers').map((e) => e.textContent);
  assert.deepEqual(shown, ['covers 2026-10', 'covers 2025-01-05..']);
  $('chips').children[0].fire('click');
  assert.equal(dom.loc.hash, '');
  assert.equal($('counts').textContent, '5 files \u00b7 6 tags');
  assert.equal($('results').all((e) => e.className === 'covers').length, 3, 'a row with no cover shows none');
  dom.loc.hash = '#covers=2025';
  dom.win.listeners.get('hashchange')();
  assert.equal($('counts').textContent, '1 of 5 files \u00b7 6 tags', 'read from the address');
  // A word is chosen as a WHEN is: a chip, kept in the address; a misspelt one says how to spell a cover.
  dom.loc.hash = '';
  dom.win.listeners.get('hashchange')();
  $('covers').value = 'opne';
  $('covers').fire('change');
  assert.equal($('covers-bad').hidden, false);
  assert.equal(dom.loc.hash, '');
  $('covers').value = 'open';
  $('covers').fire('change');
  assert.equal($('covers-bad').hidden, true);
  assert.equal(dom.loc.hash, '#covers=open');
  assert.match($('chips').text(), /covers open/);
  assert.equal($('counts').textContent, '1 of 5 files \u00b7 6 tags');
  $('chips').children[0].fire('click');
  $('covers').value = 'none';
  $('covers').fire('change');
  assert.equal(dom.loc.hash, '#covers=none');
  assert.equal($('counts').textContent, '2 of 5 files \u00b7 6 tags');
});
