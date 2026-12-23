'use strict';
/* 영상담기 화면.
   - 목록은 늘 이 기기(localStorage)에 먼저 저장하고, 드라이브를 연결하면 「영상담기/videodamgi.json」과 맞춰요.
   - 영상은 PC 프로그램(127.0.0.1:17817)이 받아요. 휴대폰에서 넣은 주소는 드라이브를 거쳐 PC가 받아요. */
const ENGINE_ORIGIN = 'http://127.0.0.1:17817';
const LOCAL = location.origin === ENGINE_ORIGIN;
const API = LOCAL ? '' : ENGINE_ORIGIN;
const MOBILE = /Android|iPhone|iPad|iPod/i.test(navigator.userAgent) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1);
const QNAME = { best: '최고 화질', 1080: '1080p', 720: '720p', audio: '소리만' };
const KEEP_DELETED = 90 * 864e5;

const $ = s => document.querySelector(s);
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => '&#' + c.charCodeAt(0) + ';');
const load = (k, d) => { try { return JSON.parse(localStorage.getItem('videodamgi.' + k)) ?? d; } catch { return d; } };
const store = (k, v) => { try { localStorage.setItem('videodamgi.' + k, JSON.stringify(v)); return true; } catch { toast('이 기기의 저장 공간이 부족해요.'); return false; } };
const newId = () => Date.now().toString(36) + Math.random().toString(36).slice(2, 8);

let items = load('items', []);
let me = load('device', ''); if (!me) store('device', me = newId());
let quality = load('quality', 'best');
let tab = 'all';
let engine = null;          // PC 프로그램 상태. 연결 안 됐으면 null
let jobs = {};              // 이 PC가 지금 받고 있는 영상
const uploads = {};         // 드라이브에 올리는 중인 영상의 진행률
let probe = LOCAL || load('probe', false);

/* ---------- 목록 ---------- */
const alive = () => items.filter(x => !x.del).sort((a, b) => b.t - a.t);
const find = id => items.find(x => x.id === id && !x.del);
function commit() { store('items', items); render(); drvSoon(); }
function change(id, patch) {
  const x = items.find(i => i.id === id); if (!x) return;
  Object.assign(x, patch, { up: Math.max(Date.now(), (x.up || 0) + 1) }); commit();
}

/* 주소 알아보기. PC 프로그램도 같은 검사를 한 번 더 해요. */
function readLink(raw) {
  let u; try { u = new URL(raw); } catch { return null; }
  if (!/^https?:$/.test(u.protocol)) return null;
  const h = u.hostname.toLowerCase(), p = u.pathname.split('/').filter(Boolean);
  if (h === 'youtu.be' || h === 'youtube.com' || h.endsWith('.youtube.com')) {
    const id = h === 'youtu.be' ? p[0] : ['shorts', 'live', 'embed', 'v'].includes(p[0]) ? p[1] : u.searchParams.get('v');
    if (!/^[\w-]{11}$/.test(id || '')) return { error: '영상 하나의 주소를 넣어 주세요. 채널이나 재생목록은 받을 수 없어요.' };
    return { site: 'youtube', url: 'https://www.youtube.com/watch?v=' + id, thumb: `https://i.ytimg.com/vi/${id}/hqdefault.jpg` };
  }
  if (h === 'pin.it') return { site: 'pinterest', url: u.href };
  if (/^([a-z0-9-]+\.)?pinterest\.(com|co\.kr|co\.uk|com\.au|com\.mx|[a-z]{2})$/.test(h)) {
    const m = u.pathname.match(/^\/pin\/(?:[^/]*--)?(\d+)(?:\/|$)/);
    if (!m) return { error: '핀 하나의 주소를 넣어 주세요. 보드나 검색 화면 주소는 받을 수 없어요.' };
    return { site: 'pinterest', url: `https://www.pinterest.com/pin/${m[1]}/` };
  }
  return null;
}

function add(text) {
  const found = (text.match(/https?:\/\/[^\s<>"']+/g) || (/^[\w.-]+\.[a-z]{2,}\//i.test(text.trim()) ? ['https://' + text.trim()] : [])).map(readLink);
  const good = found.filter(l => l && !l.error);
  if (!good.length) { hint(found.find(l => l && l.error)?.error || '유튜브나 핀터레스트 영상 주소를 넣어 주세요.'); return false; }
  let n = 0, same = 0;
  for (const l of new Map(good.map(l => [l.url, l])).values()) {
    if (alive().some(x => x.url === l.url && x.q === quality && x.st !== 'error')) { same++; continue; }
    const now = Date.now();
    items.push({ id: newId(), url: l.url, site: l.site, thumb: l.thumb || '', title: '', q: quality, st: 'queued', from: me, t: now + n, up: now }); n++;
  }
  tab = 'all'; commit();
  if (!n) hint('같은 화질로 이미 담은 영상이에요. 아래 목록에서 확인해 주세요.');
  else if (engine) hint('');
  else if (drv.on) hint('PC로 보냈어요. PC에서 영상담기를 켜 두면 자동으로 받아요.');
  else hint(MOBILE ? '목록에 담았어요. 구글 드라이브를 연결하면 PC가 받아요.' : '목록에 담았어요. PC 프로그램을 켜면 받기 시작해요.');
  if (n && same) toast(`${same}개는 이미 담은 영상이라 뺐어요.`);
  if (drv.on && !hasToken()) drvLogin().then(() => drvSync()).catch(e => toast(e.message));
  tick();
  return true;
}
const hint = s => { $('#hint').textContent = s; };

/* ---------- PC 프로그램 ---------- */
async function call(path, data) {
  const r = await fetch(API + '/api/' + path, data ? { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(data) } : {});
  const j = await r.json().catch(() => ({}));
  if (!r.ok) throw Object.assign(new Error(j.error || 'PC 프로그램이 응답하지 않아요.'), { refused: r.status === 400 });
  return j;
}

let tickTimer = 0, ticking = false;
async function tick() {
  clearTimeout(tickTimer);
  if (!probe || ticking) return;
  ticking = true;
  try {
    const s = await call('status');
    if (s.app !== 'videodamgi') throw 0;
    engine = s; jobs = Object.fromEntries(s.jobs.map(j => [j.id, j]));
    await follow();
  } catch { engine = null; jobs = {}; }
  ticking = false;
  render();
  const lively = engine && (engine.tools.busy || Object.values(jobs).some(j => j.status === 'queued' || j.status === 'downloading'));
  tickTimer = setTimeout(tick, lively ? 700 : 4000);
}

/* PC가 받은 결과를 목록에 옮기고, 기다리던 영상을 받기 시작해요. */
async function follow() {
  for (const x of items) {
    const j = jobs[x.id];
    if (x.del) { if (j && (j.status === 'queued' || j.status === 'downloading')) call('cancel', { id: x.id }).catch(() => {}); continue; }
    if (x.st === 'downloading' && x.owner === me) {
      if (!j) change(x.id, { st: 'queued' });
      else if (j.status === 'done') {
        change(x.id, { st: 'done', title: j.title, thumb: j.thumb || x.thumb, dur: j.duration, file: j.file, size: j.size, err: '' });
        if (x.from !== me && drv.on) upload(x.id);
      } else if (j.status === 'error') change(x.id, { st: 'error', title: j.title || x.title, err: j.error });
      else if (j.title && j.title !== x.title) change(x.id, { title: j.title, thumb: j.thumb || x.thumb, dur: j.duration });
    }
    if (x.st === 'queued' && engine.tools.ready) {
      try {
        await call('start', { id: x.id, url: x.url, quality: x.q });
        delete jobs[x.id];
        jobs[x.id] = { id: x.id, status: 'queued', pct: 0 };
        change(x.id, { st: 'downloading', owner: me, err: '' });
      } catch (e) { if (!e.refused) throw e; change(x.id, { st: 'error', err: e.message }); }
    }
  }
}

/* ---------- 구글 드라이브 ---------- */
const CLIENT_ID = '479052168598-ma64d5d88lfq4rcjdci3j5pi0gajigp5.apps.googleusercontent.com';
const SCOPE = 'https://www.googleapis.com/auth/drive.file';
const DAPI = 'https://www.googleapis.com/drive/v3', DUP = 'https://www.googleapis.com/upload/drive/v3';
let drv = load('drive', { on: false, folder: '', file: '' });
let token = null, tokenEnd = 0, drvState = 'login', drvVer = '', drvBusy = false, drvAgain = false, drvTimer = 0;
try { const s = JSON.parse(sessionStorage.getItem('videodamgi.token')); if (s && s.end > Date.now()) { token = s.token; tokenEnd = s.end; } } catch {}
const hasToken = () => !!token && Date.now() < tokenEnd - 60000;
const drvSet = s => { drvState = s; render(); };
const drvSoon = () => { if (drv.on && hasToken()) { clearTimeout(drvTimer); drvTimer = setTimeout(drvSync, 800); } };

function gis() {
  if (window.google?.accounts?.oauth2) return Promise.resolve();
  return new Promise((ok, no) => {
    const s = document.createElement('script'); s.src = 'https://accounts.google.com/gsi/client';
    s.onload = ok; s.onerror = () => no(new Error('구글 로그인을 불러오지 못했어요. 인터넷 연결을 확인해 주세요.'));
    document.head.append(s);
  });
}
async function drvLogin(first) {
  await gis();
  await new Promise((ok, no) => google.accounts.oauth2.initTokenClient({
    client_id: CLIENT_ID, scope: SCOPE,
    callback: r => {
      if (r.error) return no(new Error('구글 연결이 취소됐어요.'));
      if (!google.accounts.oauth2.hasGrantedAllScopes(r, SCOPE)) return no(new Error('드라이브 권한에 체크해 주셔야 연결돼요.'));
      token = r.access_token; tokenEnd = Date.now() + (r.expires_in || 3600) * 1000;
      try { sessionStorage.setItem('videodamgi.token', JSON.stringify({ token, end: tokenEnd })); } catch {}
      ok();
    },
    error_callback: e => no(new Error(e?.type === 'popup_closed' ? '로그인 창이 닫혔어요.' : '로그인 창을 열지 못했어요. 팝업 차단을 풀어 주세요.')),
  }).requestAccessToken({ prompt: first ? 'consent' : '' }));
}
async function g(url, o = {}) {
  const r = await fetch(url, { ...o, headers: { Authorization: 'Bearer ' + token, ...o.headers } });
  if (r.status === 401) { token = null; throw Object.assign(new Error('구글 로그인이 끝났어요. 다시 연결해 주세요.'), { login: true }); }
  if (!r.ok && r.status !== 308) throw Object.assign(new Error('드라이브 오류 ' + r.status), { status: r.status });
  return r;
}
const gj = async (url, method, data) => (await g(url, method ? { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(data) } : {})).json();
const search = async q => (await gj(`${DAPI}/files?fields=files(id)&orderBy=createdTime&q=${encodeURIComponent(q + ' and trashed=false')}`)).files?.[0]?.id;
const FOLDER_TYPE = 'application/vnd.google-apps.folder';
async function drvFiles() {
  if (drv.file) {
    try { const m = await gj(`${DAPI}/files/${drv.file}?fields=trashed,version`); if (!m.trashed) return m.version; }
    catch (e) { if (e.status !== 404) throw e; }
  }
  drv.folder = await search(`name='영상담기' and mimeType='${FOLDER_TYPE}'`) || (await gj(DAPI + '/files?fields=id', 'POST', { name: '영상담기', mimeType: FOLDER_TYPE })).id;
  drv.file = await search(`name='videodamgi.json' and '${drv.folder}' in parents`) ||
    (await gj(DAPI + '/files?fields=id', 'POST', { name: 'videodamgi.json', parents: [drv.folder], mimeType: 'application/json', description: '영상담기 앱의 목록이에요.' })).id;
  drvVer = ''; store('drive', drv);
  return (await gj(`${DAPI}/files/${drv.file}?fields=version`)).version;
}
/* 영상마다 마지막에 고친 쪽을 남겨요. 지운 영상은 표시를 남겨서 되살아나지 않게 해요. */
function merge(a, b) {
  const m = new Map(a.map(x => [x.id, x]));
  for (const y of b) {
    if (!y || typeof y.id !== 'string') continue;
    const x = m.get(y.id);
    if (!x || (y.up || 0) > (x.up || 0) || (y.up === x.up && JSON.stringify(y) > JSON.stringify(x))) m.set(y.id, y);
  }
  return [...m.values()].filter(x => !x.del || Date.now() - x.up < KEEP_DELETED).sort((p, q) => p.t - q.t || (p.id < q.id ? -1 : 1));
}
async function drvSync() {
  if (!drv.on) return;
  if (!hasToken()) return drvSet('login');
  if (!navigator.onLine) return drvSet('offline');
  if (drvBusy) { drvAgain = true; return; }
  drvBusy = true;
  try {
    const ver = await drvFiles(), sent = load('sent', '');
    if (ver !== drvVer || JSON.stringify(items) !== sent) {
      drvSet('busy');
      let remote = [];
      const txt = await (await g(`${DAPI}/files/${drv.file}?alt=media`)).text();
      try { const d = JSON.parse(txt); if (Array.isArray(d.items)) remote = d.items; } catch { /* 새 파일이거나 깨진 파일이면 이 기기 목록으로 다시 채워요 */ }
      items = merge(items, remote);
      if (!store('items', items)) throw new Error('저장 공간 부족');
      const body = JSON.stringify(items);
      if (body !== JSON.stringify(remote)) {
        const r = await gj(`${DUP}/files/${drv.file}?uploadType=media&fields=version`, 'PATCH', { app: 'videodamgi', items });
        drvVer = r.version;
      } else drvVer = ver;
      store('sent', body);
      tick();
    }
    drvSet('ok');
  } catch (e) { drvSet(e.login ? 'login' : navigator.onLine ? 'error' : 'offline'); }
  drvBusy = false;
  if (drvAgain) { drvAgain = false; drvSoon(); }
}
async function connect() {
  try { await drvLogin(!drv.on); drv.on = true; store('drive', drv); await drvSync(); toast('드라이브에 연결됐어요.'); }
  catch (e) { toast(e.message); }
  render();
}
/* 받은 영상을 드라이브에 올려서 휴대폰에서도 볼 수 있게 해요. 8MB씩 나눠 올려요. */
async function upload(id) {
  const x = find(id); if (!x || id in uploads || x.drive) return;
  uploads[id] = 0; render();
  try {
    if (!hasToken()) await drvLogin();
    await drvFiles();
    const r = await fetch(`${API}/api/file/${id}`); if (!r.ok) throw new Error('파일이 없어요. 옮겼거나 지운 것 같아요.');
    const blob = await r.blob(), type = x.q === 'audio' ? 'audio/mpeg' : 'video/mp4';
    const start = await g(`${DUP}/files?uploadType=resumable&fields=id`, { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Upload-Content-Type': type, 'X-Upload-Content-Length': blob.size }, body: JSON.stringify({ name: x.file, parents: [drv.folder] }) });
    const to = start.headers.get('Location'), step = 8 << 20;
    for (let at = 0; at < blob.size;) {
      const end = Math.min(at + step, blob.size);
      const p = await g(to, { method: 'PUT', headers: { 'Content-Range': `bytes ${at}-${end - 1}/${blob.size}` }, body: blob.slice(at, end) });
      if (p.status !== 308) { change(id, { drive: (await p.json()).id }); break; }
      const got = p.headers.get('Range'); at = got ? +got.split('-')[1] + 1 : end;
      uploads[id] = Math.round(at / blob.size * 100); render();
    }
    toast('드라이브에 올렸어요. 휴대폰에서도 볼 수 있어요.');
  } catch (e) { toast('드라이브에 올리지 못했어요. ' + e.message); }
  delete uploads[id]; render();
}

/* ---------- 그리기 ---------- */
const mb = n => n >= 1e9 ? (n / 1e9).toFixed(1) + 'GB' : n >= 1e6 ? Math.round(n / 1e6) + 'MB' : Math.max(1, Math.round(n / 1e3)) + 'KB';
const time = s => { s = Math.round(s); const h = Math.floor(s / 3600), m = Math.floor(s % 3600 / 60), z = n => String(n).padStart(2, '0'); return h ? `${h}:${z(m)}:${z(s % 60)}` : `${m}:${z(s % 60)}`; };
const bar = p => `<div class="bar" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow="${Math.round(p)}"><i style="width:${p}%"></i></div>`;

function stateOf(x) {
  const j = jobs[x.id];
  if (id_uploading(x)) return `<div class="state">드라이브에 올리는 중 ${uploads[x.id]}%${bar(uploads[x.id])}</div>`;
  if (x.st === 'error') return `<div class="state err">${esc(x.err)}</div>`;
  if (x.st === 'queued') return `<div class="state">${engine ? '차례를 기다리는 중' : 'PC 프로그램을 기다리는 중'}</div>`;
  if (x.st === 'downloading') {
    if (x.owner !== me) return '<div class="state">PC에서 받는 중</div>';
    if (!j || j.status === 'queued') return '<div class="state">차례를 기다리는 중</div>';
    const more = j.phase === '받는 중' ? ` ${Math.floor(j.pct)}%${j.speed ? ` · 초당 ${mb(j.speed)}` : ''}${j.eta >= 1 ? ` · ${time(j.eta)} 남음` : ''}` : '';
    return `<div class="state">${esc(j.phase || '시작하는 중')}${more}${bar(j.pct)}</div>`;
  }
  return '';
}
const id_uploading = x => x.id in uploads;
function actsOf(x) {
  const mine = x.owner === me && engine, a = [];
  if (x.st === 'done') {
    if (mine) a.push(`<button data-a="open">폴더에서 보기</button>`);
    if (x.drive) a.push(`<a href="https://drive.google.com/file/d/${encodeURIComponent(x.drive)}/view" target="_blank" rel="noopener">드라이브에서 열기</a>`);
    else if (mine && drv.on && !id_uploading(x)) a.push(`<button data-a="upload">휴대폰으로 보내기</button>`);
  }
  if (x.st === 'error') a.push('<button data-a="retry">다시 받기</button>');
  a.push(`<button class="quiet" data-a="del">${x.st === 'done' || x.st === 'error' ? '지우기' : '취소'}</button>`);
  return a.join('');
}
const htmlOf = x => `<div class="thumb"><span>${x.site === 'youtube' ? '유튜브' : '핀터레스트'}</span>${/^https:/.test(x.thumb || '') ? `<img src="${esc(x.thumb)}" alt="" loading="lazy" referrerpolicy="no-referrer">` : ''}${x.dur ? `<em>${time(x.dur)}</em>` : ''}</div>
<div class="body"><div class="title">${esc(x.title || x.url)}</div><div class="meta">${x.site === 'youtube' ? '유튜브' : '핀터레스트'} · ${QNAME[x.q] || ''}${x.size ? ' · ' + mb(x.size) : ''}</div>${stateOf(x)}<div class="acts">${actsOf(x)}</div></div>`;

const drawn = new Map();   // 바뀐 카드만 다시 그려서 썸네일이 깜빡이지 않게 해요
function render() {
  const all = alive(), doing = all.filter(x => x.st !== 'done');
  const chip = !drv.on ? ['', LOCAL ? '이 PC에 저장' : '드라이브 연결'] : { ok: ['ok', '동기화됨'], busy: ['ok', '동기화 중'], offline: ['', '인터넷 없음'], login: ['warn', '드라이브 다시 연결'], error: ['warn', '동기화 오류'] }[drvState];
  $('#sync').className = 'chip ' + chip[0]; $('#sync').textContent = chip[1];
  set($('#tabs'), [['all', '전체', all.length], ['doing', '진행 중', doing.length], ['done', '완료', all.length - doing.length]]
    .map(([k, n, c]) => `<button data-t="${k}" aria-pressed="${tab === k}">${n} ${c}</button>`).join(''));
  $('#go').textContent = engine || !MOBILE ? '받기' : 'PC로 보내기';

  let b = '';
  if (engine && !engine.tools.ready) b = engine.tools.error
    ? `<b>준비를 마치지 못했어요</b><p>${esc(engine.tools.error)}</p><p><button class="btn" data-a="prepare">다시 시도</button></p>`
    : `<b>처음 한 번만 준비하고 있어요</b><p>${esc(engine.tools.step || '확인하는 중')} ${engine.tools.pct || 0}%. 주소는 지금 넣어도 돼요.</p>${bar(engine.tools.pct || 0)}`;
  else if (!engine && LOCAL) b = '<b>PC 프로그램이 꺼져 있어요</b><p>영상담기 프로그램을 다시 실행해 주세요. 켜지면 바로 이어져요.</p>';
  else if (!engine && !MOBILE) b = `<b>이 PC에서 받으려면 프로그램이 필요해요</b><p>프로그램을 내려받아 실행한 뒤 연결을 눌러 주세요. 브라우저가 물어보면 허용을 눌러 주세요.</p><p class="line"><a class="btn main" href="videodamgi.exe" download>프로그램 받기</a> <button class="btn" data-a="probe">연결</button></p>`;
  else if (MOBILE && !drv.on) b = '<b>휴대폰에서 넣으면 PC가 받아요</b><p>PC와 휴대폰에서 같은 구글 드라이브를 연결해 주세요.</p><p><button class="btn main" data-a="connect">드라이브 연결</button></p>';
  $('#banner').hidden = !b; set($('#banner'), b);

  const show = tab === 'all' ? all : tab === 'doing' ? doing : all.filter(x => x.st === 'done'), list = $('#list');
  if (!show.length) { drawn.clear(); set(list, `<div class="empty">${all.length ? '여기에 해당하는 영상이 없어요.' : '아직 담은 영상이 없어요.<br>위에 주소를 붙여넣고 받기를 눌러 보세요.'}</div>`); return; }
  if (!drawn.size) set(list, '');
  const ids = new Set(show.map(x => x.id));
  for (const [id, c] of drawn) if (!ids.has(id)) { c.el.remove(); drawn.delete(id); }
  show.forEach((x, i) => {
    let c = drawn.get(x.id);
    if (!c) { c = { el: document.createElement('article'), html: ['', ''] }; c.el.className = 'card ' + (x.site === 'youtube' ? 'youtube' : 'pinterest'); c.el.dataset.id = x.id; drawn.set(x.id, c); }
    const [top, bottom] = htmlOf(x).split('\n');
    if (c.html[0] !== top || c.html[1] !== bottom) {
      if (c.html[0] !== top) { c.el.innerHTML = top + bottom; c.el.querySelector('img')?.addEventListener('error', e => e.target.remove()); }
      else c.el.querySelector('.body').outerHTML = bottom;
      c.html = [top, bottom];
    }
    if (list.children[i] !== c.el) list.insertBefore(c.el, list.children[i] || null);
  });
}
function set(el, html) { if (el.dataset.h !== html) { el.innerHTML = html; el.dataset.h = html; } }

let toastTimer = 0;
function toast(s) { const t = $('#toast'); t.textContent = s; t.classList.add('on'); clearTimeout(toastTimer); toastTimer = setTimeout(() => t.classList.remove('on'), 3500); }

/* ---------- 설정 ---------- */
function settings() {
  const d = $('#dlg');
  d.innerHTML = `<h3>설정</h3>
  <h4>저장 폴더</h4>${engine ? `<p>영상은 이 폴더에 들어가요.</p><div class="line"><input id="folder" value="${esc(engine.folder)}" aria-label="저장 폴더"><button class="btn" data-a="folder">바꾸기</button><button class="btn" data-a="openfolder">폴더 열기</button></div>` : '<p>PC 프로그램이 켜져 있을 때 바꿀 수 있어요.</p>'}
  <h4>구글 드라이브</h4>${LOCAL ? '<p>휴대폰과 맞추는 기능은 인터넷 주소로 연 영상담기에서 켤 수 있어요.</p>' : drv.on ? '<p>목록이 「영상담기」 폴더와 맞춰지고 있어요. 구글 로그인은 1시간쯤 뒤에 다시 눌러야 할 수 있어요.</p><div class="line"><button class="btn" data-a="connect">다시 연결</button><button class="btn" data-a="disconnect">연결 끊기</button></div>' : '<p>연결하면 PC와 휴대폰의 목록이 같아져요. 앱이 만든 파일만 볼 수 있어요.</p><button class="btn main" data-a="connect">드라이브 연결</button>'}
  <h4>알아 두세요</h4><p>내가 올렸거나 저장을 허락받은 영상만 받아 주세요. 비공개, 회원 전용, 복사 방지 영상은 받을 수 없어요.</p>
  <div class="line">${engine ? '<button class="btn" data-a="quit">PC 프로그램 끄기</button>' : ''}<button class="btn main" data-a="close">닫기</button></div>`;
  if (!d.open) d.showModal();
}
function ask(title, text, yes) {
  const d = $('#dlg');
  d.innerHTML = `<h3>${esc(title)}</h3><p>${esc(text)}</p><div class="line"><button class="btn main" id="yes">${esc(yes)}</button><button class="btn" data-a="close">그만두기</button></div>`;
  if (!d.open) d.showModal();
  return new Promise(ok => { $('#yes').onclick = () => { ok(true); d.close(); }; d.addEventListener('close', () => ok(false), { once: true }); });
}

const actions = {
  open: id => call('open', { id }),
  upload,
  retry: id => { change(id, { st: 'queued', owner: '', err: '' }); return tick(); },
  del: async id => {
    const x = find(id); if (!x) return;
    if (x.st === 'done' && !await ask('목록에서 지울까요?', '받은 영상 파일은 폴더에 그대로 남아요.', '목록에서 지우기')) return;
    if (engine && x.owner === me) call('cancel', { id }).catch(() => {});
    const i = items.findIndex(v => v.id === id);
    if (i >= 0) items[i] = { id, t: items[i].t, up: Math.max(Date.now(), items[i].up + 1), del: true };
    commit();
  },
  prepare: () => call('prepare', {}).then(tick),
  probe: async () => { probe = true; await tick(); if (engine) { store('probe', true); toast('PC 프로그램과 연결됐어요.'); } else toast('프로그램을 찾지 못했어요. 실행했는지, 허용을 눌렀는지 확인해 주세요.'); },
  connect: () => { $('#dlg').close(); return connect(); },
  disconnect: () => { drv = { on: false, folder: '', file: '' }; token = null; drvVer = ''; store('drive', drv); store('sent', ''); try { sessionStorage.removeItem('videodamgi.token'); } catch {} $('#dlg').close(); render(); toast('연결을 끊었어요. 목록은 이 기기에 남아 있어요.'); },
  folder: async () => { const r = await call('folder', { folder: $('#folder').value }); engine.folder = r.folder; toast('저장 폴더를 바꿨어요.'); },
  openfolder: () => call('open', {}),
  quit: async () => { if (!await ask('PC 프로그램을 끌까요?', '받고 있던 영상은 멈춰요. 다시 켜면 처음부터 받아요.', '끄기')) return; await call('quit', {}); await tick(); },
  close: () => $('#dlg').close(),
};
document.addEventListener('click', e => {
  const b = e.target.closest('[data-a]'); if (!b) return;
  Promise.resolve(actions[b.dataset.a](b.closest('[data-id]')?.dataset.id)).catch(err => toast(err.message));
});
$('#tabs').onclick = e => { const b = e.target.closest('[data-t]'); if (b) { tab = b.dataset.t; render(); } };
$('#gear').onclick = settings;
$('#sync').onclick = () => LOCAL ? settings() : drv.on && hasToken() ? drvSync() : connect();
$('#form').onsubmit = e => { e.preventDefault(); if (add($('#url').value)) $('#url').value = ''; };
$('#paste').onclick = async () => {
  try { $('#url').value = (await navigator.clipboard.readText()).trim(); hint(''); }
  catch { $('#url').focus(); hint('주소 칸을 길게 누르거나 Ctrl+V로 붙여넣어 주세요.'); }
};
document.querySelectorAll('[name=q]').forEach(r => { r.checked = r.value === quality; r.onchange = () => { quality = r.value; store('quality', quality); }; });

window.addEventListener('storage', e => { if (e.key === 'videodamgi.items') { items = merge(items, load('items', [])); render(); } });
window.addEventListener('online', drvSync);
document.addEventListener('visibilitychange', () => { if (!document.hidden) { drvSync(); tick(); } });
/* PC는 다른 창을 보는 동안에도 휴대폰이 보낸 주소를 받아야 해서 계속 확인해요. */
setInterval(() => { if (!document.hidden || engine) drvSync(); }, 10000);

/* 휴대폰 공유 메뉴에서 넘어온 주소 */
const shared = new URLSearchParams(location.search);
if (['url', 'text', 'title'].some(k => shared.has(k))) {
  add([shared.get('url'), shared.get('text'), shared.get('title')].filter(Boolean).join(' '));
  history.replaceState(null, '', location.pathname);
}
if ('serviceWorker' in navigator && window.isSecureContext) navigator.serviceWorker.register('sw.js').catch(() => {});
render(); tick(); drvSync();
