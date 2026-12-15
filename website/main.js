(function () {
  'use strict';

  var reduced = false;
  try { reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches; } catch (e) {}

  // ---- the Code menu: opens on click, closes on a click elsewhere or Escape ----
  var menu = document.querySelector('[data-menu]');
  if (menu) {
    var btn = menu.querySelector('button');
    var list = menu.querySelector('.menu-list');
    var setOpen = function (open) {
      btn.setAttribute('aria-expanded', open ? 'true' : 'false');
      list.hidden = !open;
    };
    btn.addEventListener('click', function () { setOpen(list.hidden); });
    document.addEventListener('pointerdown', function (e) { if (!list.hidden && !menu.contains(e.target)) setOpen(false); });
    document.addEventListener('keydown', function (e) {
      if (e.key === 'Escape' && !list.hidden) { setOpen(false); btn.focus(); }
    });
  }

  // ---- copy the install commands ----
  var status = document.getElementById('copy-status');
  Array.prototype.forEach.call(document.querySelectorAll('[data-copy]'), function (b) {
    var timer;
    b.addEventListener('click', function () {
      var text = b.getAttribute('data-copy');
      var done = function () {
        b.textContent = 'Copied';
        if (status) status.textContent = 'Install commands copied';
        clearTimeout(timer);
        timer = setTimeout(function () { b.textContent = 'Copy'; if (status) status.textContent = ''; }, 1800);
      };
      try { navigator.clipboard.writeText(text).then(done, function () {}); } catch (e) {}
    });
  });

  // ---- the replay ----
  // Each scene is a list of events at a tick (55 ms). compile() turns them into lines that know when
  // they appear, when they go, and where the cursor sits, so CSS plays the whole scene.
  var pad = function (s) { return s + ' '.repeat(Math.max(0, 20 - s.length)); };
  var B = [' │ ', 'd'];
  var tui = function (at, parts, id) { return { at: at, tag: 'tui', parts: parts, id: id }; };
  var SCENES = [
    [
      { at: 0, cmd: 'heron scout' },
      tui(18, [['heron scout · this Mac compared with each profile · ● last landed', 'i', 1]]),
      tui(18, [[pad('Profiles'), 'i', 1], B, ['> Apps · default', 'i', 1]]),
      tui(18, [[pad('> ● default'), 'g', 1], B, ['  [x] cask ghostty +settings', 'g']]),
      tui(18, [[pad('    vm'), 'i'], B, ['  [x] cask zed +settings', 'g'], [' · settings differ', 'y']]),
      tui(18, [[pad(''), 'i'], B, ['  [x] brew redis +service', 'g']]),
      tui(18, [[pad(''), 'i'], B, ['  [x] zsh (settings only)', 'g']]),
      tui(18, [[pad(''), 'i'], B, ['> [ ] cask visual-studio-code', 'y', 1]], 'vs'),
      tui(18, [[pad(''), 'i'], B, ['  [ ] cask figma', 'y']]),
      tui(18, [['green = in profile', 'g'], [' · ', 'i'], ['yellow = not in profile', 'y'], [' · ', 'i'], ['red = not on this Mac', 'r']]),
      tui(18, [[' ', 'i']], 'msg'),
      tui(18, [['↑↓ Move  Tab Profiles/Apps  Space [+] add / [-] remove  q Quit', 'd']]),
      { at: 42, set: 'vs', parts: [[pad(''), 'i'], B, ['> [+] cask visual-studio-code', 'y', 1]] },
      { at: 62, set: 'msg', parts: [['Save 1 change(s) to the profile files? y Save · n Discard · Esc Back', 'i']] },
      { at: 84, clear: 'tui' },
      { at: 84, parts: [['Saved 1 change to the profile files. Share them with heron push; apply one to this Mac with heron land <profile>.', 'i']] },
      { at: 92, parts: [['~ $ ', 'p']] }
    ],
    [
      { at: 0, cmd: 'heron push' },
      { at: 16, parts: [['Pushing overwrites these profiles on GitHub:', 'i']] },
      { at: 19, parts: [['Profile default', 'c']] },
      { at: 21, parts: [['  + cask visual-studio-code +settings', 'g']] },
      { at: 25, id: 'q', parts: [['Push and overwrite them on GitHub? y/N ', 'i']] },
      { at: 40, set: 'q', parts: [['Push and overwrite them on GitHub? y/N ', 'i'], ['y', 'i']] },
      { at: 48, parts: [['✓ Pushed 1 profile to GitHub.', 'g']] },
      { at: 56, parts: [['~ $ ', 'p']] }
    ],
    [
      { at: 0, cmd: 'heron pull' },
      { at: 16, parts: [["This Mac isn't connected to GitHub yet. heron keeps your profiles in a private repository.", 'i']] },
      { at: 18, parts: [['  c  create a new private repository (uses the GitHub CLI)', 'i']] },
      { at: 19, parts: [['  o  connect a repository you already have, such as one another Mac made', 'i']] },
      { at: 22, id: 'co', parts: [['Choose c or o: ', 'i']] },
      { at: 36, set: 'co', parts: [['Choose c or o: ', 'i'], ['o', 'i']] },
      { at: 40, typed: 'https://github.com/you/heron-config', parts: [['Repository URL: ', 'i']] },
      { at: 84, parts: [['✓ Updated 2 profiles: default, vm.', 'g']] },
      { at: 87, parts: [['Apps and settings on this Mac are unchanged. Apply a profile with: heron land default', 'i']] },
      { at: 95, parts: [['~ $ ', 'p']] }
    ],
    [
      { at: 0, cmd: 'heron land default' },
      { at: 24, parts: [['Comparing this Mac with profile default…', 'd']] },
      tui(34, [['Land profile default on this Mac. Space toggles, Enter applies, q quits. Uninstalls start unticked.', 'i']]),
      { at: 34, tag: 'tui', hl: 1, parts: [['> [x] + cask ghostty  install', 'i', 1]] },
      tui(34, [['  [x] + cask zed  install', 'i']]),
      tui(34, [['  [x] + cask visual-studio-code  install', 'i']]),
      tui(34, [['  [x] + brew redis  install', 'i']]),
      tui(34, [['  [x] ~ ghostty settings  restore · after installing', 'i']]),
      tui(34, [['  [x] ~ zed settings  restore · after installing', 'i']]),
      tui(34, [['  [x] ~ visual-studio-code settings  restore · after installing', 'i']]),
      tui(34, [['  [x] ~ zsh settings  restore · ~/.zshrc, ~/.p10k.zsh', 'i']]),
      tui(34, [['  [ ] - cask firefox  uninstall · not in the profile', 'i']]),
      tui(34, [['↑↓ Move  Space Select  a All  Enter Confirm  ? Help  q Quit', 'd']]),
      { at: 62, clear: 'tui' },
      { at: 62, parts: [['Installing (4):', 'y'], [' ghostty, zed, visual-studio-code, redis', 'i']] },
      { at: 68, parts: [['==> Installing Cask ghostty', 'd']] },
      { at: 74, parts: [['==> Installing Cask zed', 'd']] },
      { at: 80, parts: [['==> Installing Cask visual-studio-code', 'd']] },
      { at: 88, parts: [['✓ Homebrew finished installing.', 'g']] },
      { at: 93, parts: [['✓ ghostty settings restored: 14 settings, 1 file', 'g']] },
      { at: 97, parts: [['✓ zed settings restored: 23 settings, 2 files', 'g']] },
      { at: 101, parts: [['✓ visual-studio-code settings restored: 41 settings, 3 files', 'g']] },
      { at: 105, parts: [['✓ zsh settings restored: 86 settings, 2 files', 'g']] },
      { at: 112, parts: [['✓ Landed profile default.', 'g', 1]] },
      { at: 120, parts: [['~ $ ', 'p']] }
    ]
  ];
  var TITLES = ['zsh, your Mac', 'zsh, your Mac', 'zsh, the new Mac', 'zsh, the new Mac'];
  var TICK = 55, HOLD = 4200;

  var compile = function (ev) {
    var lines = [], byId = {};
    ev.forEach(function (e) {
      var t = e.at * TICK;
      if (e.clear) {
        lines.forEach(function (l) { if (l.tag === e.clear && l.r == null) l.r = t; });
        return;
      }
      if (e.set) {
        var old = byId[e.set];
        if (!old) return;
        old.r = t;
        var nl = { id: e.set, tag: old.tag, hl: old.hl, a: t, parts: e.parts };
        lines.splice(lines.indexOf(old) + 1, 0, nl);
        byId[e.set] = nl;
        return;
      }
      var l = { id: e.id, tag: e.tag, hl: e.hl, a: t, parts: e.cmd ? [['~ $ ', 'p']] : (e.parts || []) };
      if (e.cmd) l.typed = e.cmd;
      if (e.typed) l.typed = e.typed;
      lines.push(l);
      if (e.id) byId[e.id] = l;
    });
    var end = 0;
    lines.forEach(function (l) {
      var te = l.a + (l.typed ? l.typed.length * TICK : 0);
      if (te > end) end = te;
      if (l.r != null && l.r > end) end = l.r;
    });
    var frag = document.createDocumentFragment();
    lines.forEach(function (l) {
      var next = Infinity;
      lines.forEach(function (o) { if (o !== l && o.a > l.a && o.a < next) next = o.a; });
      var cb = Math.min(next, l.r != null ? l.r : Infinity);
      var div = document.createElement('div');
      div.className = 'ln tl' + (l.r != null ? ' rm' : '') + (l.hl ? ' hl' : '');
      div.style.animationDelay = l.r != null ? (l.a + 'ms, ' + l.r + 'ms') : (l.a + 'ms');
      l.parts.forEach(function (p) {
        var s = document.createElement('span');
        s.className = 'c-' + p[1] + (p[2] ? ' b' : '');
        s.textContent = p[0];
        div.appendChild(s);
      });
      var n = l.typed ? l.typed.length : 0;
      if (n) {
        var ty = document.createElement('span');
        ty.className = 'ty';
        ty.textContent = l.typed;
        ty.style.width = n + 'ch';
        ty.style.animationDuration = (n * TICK) + 'ms';
        ty.style.animationTimingFunction = 'steps(' + n + ', end)';
        ty.style.animationDelay = l.a + 'ms';
        div.appendChild(ty);
      }
      // the cursor sits on the newest untagged line until the next line arrives
      if (!l.tag && cb > l.a) {
        var cw = document.createElement('span');
        cw.className = 'curw';
        cw.style.animationDelay = l.a + 'ms, ' + (cb === Infinity ? 9999999 : cb) + 'ms';
        var cur = document.createElement('span');
        cur.className = 'cur';
        cw.appendChild(cur);
        div.appendChild(cw);
      }
      frag.appendChild(div);
    });
    return { total: end + HOLD, frag: frag };
  };

  var replay = document.getElementById('replay');
  var body = document.getElementById('replay-body');
  var title = document.getElementById('replay-title');
  var verbs = Array.prototype.slice.call(document.querySelectorAll('[data-verb]'));
  if (!replay || !body) return;

  var auto = !reduced, started = false, timer, io;

  var show = function (i) {
    clearTimeout(timer);
    verbs.forEach(function (v, j) { v.setAttribute('aria-pressed', j === i ? 'true' : 'false'); });
    if (title) title.textContent = TITLES[i];
    var sc = compile(SCENES[i]);
    body.textContent = '';
    body.appendChild(sc.frag);
    body.scrollTop = 0;
    if (auto) timer = setTimeout(function () { show((i + 1) % SCENES.length); }, sc.total);
  };

  // keep the newest line in view while a scene plays
  body.addEventListener('animationstart', function (e) {
    if (e.animationName === 'tlIn') body.scrollTop = body.scrollHeight;
  });

  verbs.forEach(function (v, i) {
    v.addEventListener('click', function () {
      auto = false;
      started = true;
      if (io) io.disconnect();
      show(i);
    });
  });

  if (reduced || typeof IntersectionObserver !== 'function') {
    started = true;
    show(0);
  } else {
    // the replay starts the first time most of its terminal is on screen
    io = new IntersectionObserver(function (entries) {
      if (started || !entries.some(function (e) { return e.isIntersecting; })) return;
      started = true;
      io.disconnect();
      show(0);
    }, { threshold: 0.4 });
    io.observe(replay);
  }
})();
