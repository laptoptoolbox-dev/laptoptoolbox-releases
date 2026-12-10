(function () {
  'use strict';
  var $ = function (s) { return document.querySelector(s); };
  var ws = null, cv = $('#cv'), ctx = cv.getContext('2d'), leftTimer = null, leftSec = 0, hb = null, retry = 0, stopping = false;

  function show(id) {
    $('#gate').classList.toggle('hide', id !== 'gate');
    $('#login').classList.toggle('hide', id !== 'login');
    $('#remote').classList.toggle('hide', id !== 'remote');
  }
  function err(m) { $('#err').textContent = m || ''; }

  /* الرقم القصير اللي جاي في رابط الـQR — للمقارنة مع اللي على شاشة اللاب */
  (function () {
    var m = (location.hash || '').match(/c=([0-9A-Fa-f]{4}-?[0-9A-Fa-f]{4})/);
    var box = $('#qrnum');
    if (!m || !box) { return; }
    var v = m[1].toUpperCase();
    if (v.indexOf('-') < 0) { v = v.slice(0, 4) + '-' + v.slice(4); }
    box.textContent = v;
    $('#qrrow').classList.remove('hide');
  })();

  function startTimer(left) {
    leftSec = left;
    clearInterval(leftTimer);
    $('#left').textContent = Math.ceil(leftSec / 60) + ' دقيقة';
    leftTimer = setInterval(function () {
      leftSec--;
      $('#left').textContent = leftSec > 60 ? Math.ceil(leftSec / 60) + ' دقيقة' : leftSec + ' ثانية';
      if (leftSec <= 0) { stop('انتهت المدة. أغلق من الحاسوب واطلب كودًا جديدًا.'); }
    }, 1000);
  }

  function stop(msg) {
    stopping = true;
    clearInterval(leftTimer);
    if (hb) { clearInterval(hb); hb = null; }
    if (ws) { try { ws.close(); } catch (e) {} ws = null; }
    show('login');
    err(msg || '');
  }

  /* نبضة كل ٢٥ ثانية: بتخلّي السيرفر عارف إن الموبايل لسه معاه */
  function heartbeat() {
    if (hb) { clearInterval(hb); }
    hb = setInterval(function () { if (ws && ws.readyState === 1) { ws.send(JSON.stringify({ t: 'p' })); } }, 25000);
  }

  function connect() {
    stopping = false;
    var proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    ws = new WebSocket(proto + '//' + location.host + '/ws');
    ws.binaryType = 'blob';
    ws.onopen = function () { retry = 0; $('#state').textContent = 'متصل'; heartbeat(); };
    ws.onclose = function () {
      if (hb) { clearInterval(hb); hb = null; }
      if (stopping) { return; }
      if ($('#remote').classList.contains('hide')) { return; }
      // الجلسة لسه صالحة؟ نجرّب نرجع لوحدنا بدل ما نرجّع المستخدم لشاشة الكود
      if (leftSec > 0 && retry < 10) {
        retry++;
        $('#state').textContent = 'جارٍ إعادة المحاولة… (' + retry + ')';
        setTimeout(function () { if (!stopping) { connect(); } }, 1500);
      } else {
        stop('انقطع الاتصال. أغلق من الحاسوب واطلب كودًا جديدًا.');
      }
    };
    ws.onerror = function () { $('#state').textContent = 'مشكلة في الاتصال'; };
    ws.onmessage = function (ev) {
      if (typeof ev.data === 'string') {
        try { var m = JSON.parse(ev.data); if (m.t === 'err') err(m.msg); } catch (e) {}
        return;
      }
      createImageBitmap(ev.data).then(function (bmp) {
        if (cv.width !== bmp.width || cv.height !== bmp.height) { cv.width = bmp.width; cv.height = bmp.height; }
        ctx.drawImage(bmp, 0, 0);
        bmp.close();
      }).catch(function () {});
    };
  }

  function send(o) { if (ws && ws.readyState === 1) ws.send(JSON.stringify(o)); }

  /* بوابة الجهاز: الصفحة مش بتعرض فورم الكود غير لما اللاب يقول إن الجهاز ده معتمد.
     الاعتماد بيحصل بإيد المستخدم على اللاب — مفيش اعتماد تلقائي. */
  var gateTimer = null;
  function gate() {
    fetch('/api/r/whoami', { cache: 'no-store' })
      .then(function (r) { return r.json(); })
      .then(function (j) {
        if (!j.on) { show('gate'); $('#gatem').textContent = j.why || 'التحكم مغلق على الحاسوب.'; $('#gateh').textContent = ''; schedule(5000); return; }
        if (j.approved) {
          clearTimeout(gateTimer); gateTimer = null;
          if (j.devname) { $('#devname').textContent = j.devname; $('#devline').classList.remove('hide'); }
          show('login');
          return;
        }
        show('gate');
        if (j.needApproval) {
          $('#gatem').textContent = 'هذا الجهاز غير معتمد على الحاسوب بعد.';
          $('#gateh').textContent = 'افتح البرنامج على الحاسوب، تبويب «التحكم من الهاتف»، واضغط «اعتمد» بجانب اسم الجهاز. وستُفتح هذه الصفحة تلقائيًا فور اعتماده.';
          schedule(3000);
        } else {
          $('#gatem').textContent = j.why || 'هذا الجهاز غير مسموح له.';
          $('#gateh').textContent = '';
          schedule(8000);
        }
      })
      .catch(function () {
        show('gate');
        $('#gatem').textContent = 'لا أستطيع الوصول إلى الحاسوب.';
        $('#gateh').textContent = 'تأكد من أن الحاسوب يفتح البرنامج ومفعّل للتحكم.';
        schedule(5000);
      });
  }
  function schedule(ms) {
    if (gateTimer) { clearTimeout(gateTimer); }
    gateTimer = setTimeout(gate, ms);
  }
  gate();

  $('#go').addEventListener('click', function () {
    var code = ($('#code').value || '').trim();
    if (!/^[0-9]{8}$/.test(code)) { err('الكود من ٨ أرقام.'); return; }
    err('');
    fetch('/api/r/auth', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ code: code }) })
      .then(function (r) { return r.json(); })
      .then(function (j) {
        if (!j.ok) { err(j.why || 'لم أستطع فتح جلسة.'); return; }
        show('remote');
        startTimer(j.left || 1200);
        connect();
      })
      .catch(function () { err('لا أستطيع الوصول إلى الحاسوب. تأكد من أنك على الشبكة نفسها.'); });
  });

  $('#quit').addEventListener('click', function () { stop(''); });
  $('#kbtn').addEventListener('click', function () { $('#kb').classList.toggle('hide'); });
  $('#full').addEventListener('click', function () {
    var el = $('#wrap');
    if (document.fullscreenElement) { document.exitFullscreen(); } else if (el.requestFullscreen) { el.requestFullscreen(); }
  });
  $('#rclick').addEventListener('click', function () { send({ t: 'md', b: 2 }); setTimeout(function () { send({ t: 'mu', b: 2 }); }, 60); });
  $('#wup').addEventListener('click', function () { send({ t: 'w', d: 3 }); });
  $('#wdn').addEventListener('click', function () { send({ t: 'w', d: -3 }); });
  $('#sendtxt').addEventListener('click', function () {
    var s = $('#txt').value;
    if (s) { send({ t: 'txt', s: s }); $('#txt').value = ''; }
  });
  Array.prototype.forEach.call(document.querySelectorAll('#keys button[data-k]'), function (b) {
    b.addEventListener('click', function () {
      var k = b.getAttribute('data-k');
      send({ t: 'k', k: k, d: 1 });
      setTimeout(function () { send({ t: 'k', k: k, d: 0 }); }, 50);
    });
  });

  /* اللمس: إصبع واحد = تحريك + ضغط، إصبعين = تمرير */
  var pointers = {}, moved = false, lastY = 0, downSent = false;
  function norm(e) {
    var r = cv.getBoundingClientRect();
    return { x: Math.min(Math.max((e.clientX - r.left) / r.width, 0), 1), y: Math.min(Math.max((e.clientY - r.top) / r.height, 0), 1) };
  }
  cv.addEventListener('pointerdown', function (e) {
    pointers[e.pointerId] = e;
    var n = Object.keys(pointers).length;
    if (n === 1) {
      var p = norm(e);
      send({ t: 'm', x: p.x, y: p.y });
      send({ t: 'md', b: 0 });
      downSent = true; moved = false; lastY = e.clientY;
      cv.setPointerCapture(e.pointerId);
    } else if (n === 2) {
      if (downSent) { send({ t: 'mu', b: 0 }); downSent = false; }
      lastY = e.clientY;
    }
  });
  cv.addEventListener('pointermove', function (e) {
    if (!pointers[e.pointerId]) { return; }
    pointers[e.pointerId] = e;
    var n = Object.keys(pointers).length;
    if (n >= 2) {
      var dy = e.clientY - lastY;
      if (Math.abs(dy) > 8) { send({ t: 'w', d: dy > 0 ? -2 : 2 }); lastY = e.clientY; }
      return;
    }
    var p = norm(e);
    if (Math.abs(e.clientY - lastY) > 3) { moved = true; }
    send({ t: 'm', x: p.x, y: p.y });
  });
  function up(e) {
    delete pointers[e.pointerId];
    if (downSent && Object.keys(pointers).length === 0) { send({ t: 'mu', b: 0 }); downSent = false; }
  }
  cv.addEventListener('pointerup', up);
  cv.addEventListener('pointercancel', up);
  cv.addEventListener('wheel', function (e) { e.preventDefault(); send({ t: 'w', d: e.deltaY > 0 ? -2 : 2 }); }, { passive: false });
})();
