(() => {
  const $ = (s, r = document) => r.querySelector(s), $$ = (s, r = document) => [...r.querySelectorAll(s)];
  $$('[data-toggle]').forEach(b => b.onclick = () => document.getElementById(b.dataset.toggle).classList.toggle('open'));
  $$('[data-submit]').forEach(s => s.onchange = () => s.form.submit());
  $$('[data-print]').forEach(b => b.onclick = () => print());
  const sent = new WeakMap();
  document.addEventListener('submit', e => {
    const b = e.submitter, f = e.target; if (b && b.dataset.confirm && !confirm(b.dataset.confirm)) return e.preventDefault();
    if (e.defaultPrevented || f.getAttribute('method') !== 'post') return;
    const what = [b?.getAttribute('formaction') || f.getAttribute('action'), ...[...new FormData(f)].map(([k, v]) => k + '=' + (v.name ?? v)), b?.name, b?.value].join('\n');
    if (sent.get(f) === what) return e.preventDefault(); // a double click sends the same form only once
    setTimeout(() => { if (!e.defaultPrevented) { sent.set(f, what); setTimeout(() => sent.delete(f), 10000); } });
  });
  const links = $$('aside nav a').filter(a => location.pathname === a.pathname || (!['/app', '/admin'].includes(a.pathname) && location.pathname.startsWith(a.pathname + '/')));
  if (links.length) links.at(-1).classList.add('on');
  if (document.body.classList.contains('app')) {
    const es = new EventSource('/app/live'); window.live = es;
    es.addEventListener('entry', e => { const t = document.createElement('a'); t.className = 'toast'; t.textContent = 'A device sent an entry'; t.href = '/app/day/' + JSON.parse(e.data).day; document.body.append(t); setTimeout(() => t.remove(), 6000); });
    addEventListener('pagehide', () => es.close()); addEventListener('pageshow', e => { if (e.persisted) location.reload(); });
    es.addEventListener('notification', e => {
      const d = JSON.parse(e.data), u = $('#unread'); u.hidden = false; u.textContent = +(u.textContent || 0) + 1;
      const t = document.createElement('a'); t.className = 'toast'; t.textContent = d.title; t.href = d.href || '/app/notifications'; document.body.append(t); setTimeout(() => t.remove(), 6000);
    });
  }

  // the journal closes on the screen as well, not only on the server
  const wait = +document.body.dataset.lock * 60e3;
  if (wait) {
    let last = Date.now(), told = last, veil = null;
    const post = (url, body) => fetch(url, { method: 'POST', body, headers: { 'X-Quiet': '1' }, redirect: 'manual' });
    const unsaved = () => $$('textarea, input[type=text], input:not([type])').some(f => f.value !== f.defaultValue);
    const shut = () => {
      if (veil) return;
      if (window.stopSpeech) window.stopSpeech();
      if (!unsaved()) { location.replace('/app/locked?next=' + encodeURIComponent(location.pathname)); return; }
      veil = document.createElement('div'); veil.className = 'veil'; veil.setAttribute('role', 'dialog'); veil.setAttribute('aria-label', 'Locked');
      veil.innerHTML = '<form class="form"><h2 class="first">Your journal is locked</h2><p>What you were writing is still here.</p><label>Password<input type="password" autocomplete="current-password" required></label><p class="late" role="alert"></p><button class="btn">Unlock</button></form>';
      const rest = [...document.body.children]; rest.forEach(x => x.inert = true); document.body.append(veil);
      const f = $('form', veil), p = $('input', f); p.focus();
      f.onsubmit = async e => {
        e.preventDefault(); e.stopPropagation();
        const b = new URLSearchParams({ password: p.value }); p.value = '';
        try {
          const r = await post('/app/unlock', b), d = r.type === 'opaqueredirect' ? { error: 'You were signed out. Copy nothing yet: sign in again in another tab, then unlock here.' } : await r.json();
          if (!r.ok) { $('.late', f).textContent = d.error; return; }
          rest.forEach(x => x.inert = false); veil.remove(); veil = null; last = told = Date.now();
        } catch { $('.late', f).textContent = 'The server did not answer.'; }
      };
    };
    const seen = () => {
      if (veil) return;
      const now = Date.now(); if (now - last >= wait) { shut(); return; }
      last = now;
      if (now - told > Math.min(60e3, wait / 3)) { told = now; post('/app/awake').then(r => { if (r.status === 423) shut(); }).catch(() => {}); }
    };
    ['keydown', 'pointerdown', 'scroll', 'input'].forEach(n => addEventListener(n, seen, { passive: true, capture: true }));
    setInterval(() => { if (Date.now() - last >= wait) shut(); }, 5e3);
    document.addEventListener('visibilitychange', () => { if (!document.hidden && Date.now() - last >= wait) shut(); });
  }

  $$('[data-once]').forEach(b => b.form.addEventListener('submit', () => setTimeout(() => { b.disabled = true; b.textContent = 'Working…'; })));

  // offer the time zone of this browser when it differs from the journal's
  const zone = document.body.dataset.zone, here = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const off = z => { try { return [0, 1, 2, 3].map(q => new Date(Date.UTC(2026, q * 3, 15)).toLocaleString('en', { timeZone: z })).join(); } catch { return ''; } };
  if (zone && here && off(zone) !== off(here) && sessionStorage.zoneLeft !== here) {
    const f = document.createElement('form'); f.method = 'post'; f.action = '/app/zone'; f.className = 'flash row between';
    const t = document.createElement('span'); t.textContent = `This device is in ${here.replaceAll('_', ' ')}, your journal in ${zone.replaceAll('_', ' ')}.`;
    const v = document.createElement('input'); v.type = 'hidden'; v.name = 'zone'; v.value = here;
    const y = document.createElement('button'); y.className = 'btn small'; y.textContent = 'Use the time here';
    const n = document.createElement('button'); n.type = 'button'; n.className = 'btn small ghost'; n.textContent = 'Leave it'; n.onclick = () => { sessionStorage.zoneLeft = here; f.remove(); };
    const r = document.createElement('span'); r.className = 'row'; r.append(y, n); f.append(t, v, r); $('main').prepend(f);
  }

  if (innerWidth < 520) $('.cells .now')?.closest('.mon').scrollIntoView();

  const form = $('#compose');
  if (form) {
    const text = $('textarea', form), file = $('input[type=file]', form), shown = $('.shown', form);
    let address = '';
    const show = f => { if (address) URL.revokeObjectURL(address); shown.hidden = !f; if (f) { address = URL.createObjectURL(f); } };
    const small = async f => { // large pictures shrink here, which also leaves their hidden data behind
      const b = await createImageBitmap(f, { imageOrientation: 'from-image' }), k = Math.min(1, 1600 / Math.max(b.width, b.height));
      const c = document.createElement('canvas'); c.width = Math.max(1, Math.round(b.width * k)); c.height = Math.max(1, Math.round(b.height * k));
      const x = c.getContext('2d'); x.fillStyle = '#fff'; x.fillRect(0, 0, c.width, c.height); x.drawImage(b, 0, 0, c.width, c.height);
      const o = await new Promise(r => c.toBlob(r, 'image/jpeg', .86)); return new File([o], 'picture.jpg', { type: 'image/jpeg' });
    };
    file.onchange = async () => {
      let f = file.files[0]; if (!f) { show(); return; }
      try { f = await small(f); const d = new DataTransfer(); d.items.add(f); file.files = d.files; } catch { /* the server checks the picture anyway */ }
      show(f); const r = new FileReader(); r.onload = () => { $('img', shown).src = r.result; }; r.readAsDataURL(f);
    };
    $('button', shown).onclick = () => { file.value = ''; show(); };

    const Speech = window.SpeechRecognition || window.webkitSpeechRecognition, speak = $('#speak'), bar = $('.heard', form);
    if (Speech) {
      let run = null, base = '';
      const stop = () => { const r = run; run = null; bar.hidden = true; speak.hidden = false; if (r) { r.onresult = r.onend = r.onerror = null; r.abort(); } };
      window.stopSpeech = stop; speak.hidden = false;
      speak.onclick = () => {
        if (localStorage.speechTold !== '1') {
          if (!confirm('Your browser turns speech into text. Some browsers send the sound to their maker for that. Dogear only receives the text. Start listening?')) return;
          localStorage.speechTold = '1';
        }
        base = text.value && !/\s$/.test(text.value) ? text.value + ' ' : text.value;
        const r = run = new Speech(); r.lang = navigator.language; r.continuous = true; r.interimResults = true;
        r.onresult = e => {
          let sure = '', maybe = '';
          for (const x of e.results) x.isFinal ? sure += x[0].transcript : maybe += x[0].transcript;
          text.value = base + sure + maybe; form.elements.spoken.value = '1'; $('span', bar).textContent = maybe;
        };
        r.onerror = e => { stop(); alert(e.error === 'not-allowed' ? 'The browser did not allow the microphone.' : 'Dictation stopped: ' + e.error); };
        r.onend = stop; // it never starts again by itself
        try { r.start(); bar.hidden = false; speak.hidden = true; } catch { stop(); }
      };
      $('button', bar).onclick = stop; form.addEventListener('submit', stop); addEventListener('pagehide', stop);
      document.addEventListener('visibilitychange', () => { if (document.hidden && run) stop(); });
    }
  }

  const bring = $('#bring');
  if (bring) bring.addEventListener('submit', async e => {
    const f = bring.elements.file.files[0], part = 4 << 20;
    if (!f || f.size <= part || e.defaultPrevented) return;
    e.preventDefault();
    const bar = $('progress', bring), b = $('button', bring); bar.hidden = false; b.disabled = true;
    try {
      for (let n = 0; n * part < f.size; n++) {
        const r = await fetch(`/app/files/part?id=${bring.elements.parcel.value}&n=${n}`, { method: 'POST', body: f.slice(n * part, (n + 1) * part) });
        if (!r.ok) throw new Error((await r.json().catch(() => ({}))).error || 'The file did not arrive.');
        bar.value = 100 * Math.min(1, (n + 1) * part / f.size);
      }
      bring.elements.size.value = f.size; bring.elements.name.value = f.name; bring.elements.file.disabled = true; bring.submit();
    } catch (x) { alert(x.message); b.disabled = false; bar.hidden = true; }
  });
})();
