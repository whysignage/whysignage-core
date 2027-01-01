  var WAY_MS = 6000;
  function part(t, from, to) {
    return Math.min(1, Math.max(0, (t - from) / (to - from)));
  }
  function show(list, index) {
    list.forEach(function (el, i) { el.setAttribute('opacity', i === index ? 1 : 0); });
  }
  function drawWay(ms) {
    var $ = function (s) { return document.querySelectorAll('#panel-wayfinder ' + s); };
    var routes = $('.route');
    var n = Math.floor(ms / WAY_MS) % routes.length;
    var t = ms % WAY_MS / 1000;
    var route = routes[n];
    var len = route.getTotalLength();
    var walk = part(t, 1.7, 4.8);
    walk = walk * walk * (3 - 2 * walk);
    var me = route.getPointAtLength(len * walk);
    var end = route.getPointAtLength(len);
    var row = 270 * n;
    var tap = part(t, 0, 0.7);

    $('.way-pick')[0].setAttribute('y', 370 + row);
    $('.way-tap')[0].setAttribute('cy', 475 + row);
    $('.way-tap')[0].setAttribute('r', 30 + 80 * tap);
    $('.way-tap')[0].setAttribute('opacity', 1 - tap);
    show($('.way-room'), n);
    show($('.way-name'), n);
    show(routes, n);
    route.style.strokeDashoffset = 1 - part(t, 0.4, 1.6);
    $('.way-me')[0].setAttribute('cx', me.x);
    $('.way-me')[0].setAttribute('cy', me.y);
    // dots flow towards the destination, and a halo follows the visitor
    $('.way-flow')[0].setAttribute('d', route.getAttribute('d'));
    $('.way-flow')[0].setAttribute('opacity', t > 1.6 ? 1 : 0);
    $('.way-flow')[0].style.strokeDashoffset = -t * 160 % 40;
    $('.way-halo')[0].setAttribute('cx', me.x);
    $('.way-halo')[0].setAttribute('cy', me.y);
    $('.way-halo')[0].setAttribute('r', 32 + 60 * (t * 1.3 % 1));
    $('.way-halo')[0].setAttribute('opacity', 0.45 * (1 - t * 1.3 % 1));
    ['.way-end', '.way-ring'].forEach(function (s) {
      $(s)[0].setAttribute('cx', end.x);
      $(s)[0].setAttribute('cy', end.y);
    });
    $('.way-ring')[0].setAttribute('r', 30 + 60 * (t % 1));
    $('.way-ring')[0].setAttribute('opacity', 1 - t % 1);
    // straight on, then the turn, then arrived
    var toTurn = Math.abs(end.x - me.x);
    show($('.way-arrow'), walk === 1 ? 2 : toTurn > 120 ? 1 : 0);
    // a left turn is the same arrow mirrored
    $('.way-arrow')[0].setAttribute('transform', end.y < 460 ? 'translate(900 0) scale(-1 1)' : '');
    $('.way-dist')[0].textContent = Math.round(len * (1 - walk) / 31) + ' m';
    // the phone follows the walk; the kiosk's QR code lights up as the route is handed over
    $('.way-prog')[0].setAttribute('width', 14 + 426 * walk);
    var qr = part(t, 0.7, 1.7);
    $('.way-qr')[0].setAttribute('opacity', qr > 0 && qr < 1 ? Math.sin(qr * Math.PI) : 0);
  }

  // Shop scene: the playlist builds itself, and light moves over the objects.
  var SHOP_MS = 6000;
  function ease(x) { return x * x * (3 - 2 * x); }
  // keep the transform the build gives text for right-to-left pages
  function move(el, t) {
    if (el.baseTransform === undefined) el.baseTransform = el.getAttribute('transform') || '';
    el.setAttribute('transform', t + ' ' + el.baseTransform);
  }
  function drawShop(ms) {
    var $ = function (s) { return document.querySelectorAll('#panel-retail ' + s); };
    var t = ms % SHOP_MS / 1000;
    var out = 1 - part(t, 5.6, 6);
    $('.shop-in').forEach(function (el, i) {
      var p = ease(part(t, 0.15 + i * 0.12, 0.75 + i * 0.12));
      el.setAttribute('opacity', p * out);
      move(el, 'translate(0 ' + (1 - p) * 40 + ')');
    });
    // the price lands with a little overshoot
    var price = part(t, 0.9, 1.4);
    var pop = 1 + 0.12 * Math.sin(price * Math.PI);
    $('.shop-price')[0].setAttribute('opacity', price * out);
    move($('.shop-price')[0], 'translate(80 1490) scale(' + pop * (0.7 + 0.3 * price) + ') translate(-80 -1490)');
    $('.shop-sheen')[0].setAttribute('x', -700 + 2000 * ease(part(t, 1.6, 2.9)));
    $('.shop-light')[0].setAttribute('cx', 1150 - 420 * Math.cos(2 * Math.PI * t / 6));
    $('.shop-gloss').forEach(function (el) {
      el.setAttribute('transform', 'translate(' + 16 * Math.sin(2 * Math.PI * t / 6) + ' 0)');
    });
    $('.shop-halo')[0].setAttribute('r', 330 + 16 * Math.sin(2 * Math.PI * t / 3));
  }

  // Radio scene: music plays, an ad comes in, the music ducks under it
  // and the wall shows the same offer the speakers announce.
  var RADIO_MS = 6000;
  function drawRadio(ms) {
    var $ = function (s) { return document.querySelectorAll('#panel-radio ' + s); };
    var t = ms % RADIO_MS / 1000;
    var duck = ease(part(t, 2, 2.6)) - ease(part(t, 5, 5.6));
    var levels = [
      0.78 - 0.56 * duck + 0.06 * Math.sin(t * 9) + 0.04 * Math.sin(t * 23),
      duck * (0.82 + 0.06 * Math.sin(t * 13))
    ];
    $('.radio-lv').forEach(function (el, i) {
      var base = +el.getAttribute('data-b'), full = +el.getAttribute('data-h');
      el.setAttribute('y', base - full * levels[i]);
      el.setAttribute('height', full * levels[i]);
    });
    $('.radio-duck')[0].setAttribute('opacity', 0.25 + 0.75 * duck);
    // the operator taps "play ad" just before it starts
    var reach = ease(part(t, 1, 1.5));
    var tap = part(t, 1.5, 2.1);
    var finger = $('.radio-finger')[0];
    finger.setAttribute('cx', 660 - 65 * reach);
    finger.setAttribute('cy', 1180 - 118 * reach);
    finger.setAttribute('opacity', 0.55 * (part(t, 0.9, 1.1) - part(t, 2.1, 2.4)));
    $('.radio-tap')[0].setAttribute('r', 30 + 90 * tap);
    $('.radio-tap')[0].setAttribute('opacity', tap > 0 && tap < 1 ? 1 - tap : 0);
    $('.radio-btn')[0].setAttribute('fill', tap > 0 && tap < 0.35 ? '#fff0b3' : '#ffc81f');
    $('.radio-np')[0].setAttribute('opacity', 1 - duck);
    $('.radio-promo')[0].setAttribute('opacity', duck);
    $('.radio-eq').forEach(function (el, i) {
      var h = 24 + 136 * (0.5 + 0.5 * Math.sin(t * (5 + i % 4) + i * 1.7));
      el.setAttribute('y', 760 - h);
      el.setAttribute('height', h);
    });
    $('.radio-vinyl')[0].setAttribute('transform', 'rotate(' + t * 60 + ' 410 450)');
    $('.radio-live')[0].setAttribute('opacity', t % 1 < 0.6 ? 1 : 0.3);
    $('.radio-sw').forEach(function (el, i) {
      var h = 12 + 44 * Math.abs(Math.sin(t * 8 + i * 1.3));
      el.setAttribute('y', 728 - h / 2);
      el.setAttribute('height', h);
    });
    $('.radio-ring').forEach(function (el, i) {
      var p = (t * 0.8 + i / 3) % 1;
      el.setAttribute('r', 140 + 240 * p);
      el.setAttribute('opacity', 0.6 * (1 - p));
      el.setAttribute('stroke', duck > 0.5 ? '#ffc81f' : '#2bd88a');
    });
    $('.radio-cone')[0].setAttribute('r', 78 + 7 * Math.sin(t * 20));
    // notes leave the speaker and drift past its edges: no screen needed
    $('.radio-note').forEach(function (el, i) {
      var p = (t / 3 + i / 6) % 1;
      var side = i % 2 ? 1 : -1;
      var x = 450 + side * (40 + 440 * p) + 40 * Math.sin(p * 7 + i);
      var y = 780 - 980 * p;
      el.setAttribute('transform', 'translate(' + x + ' ' + y + ') rotate(' + 18 * Math.sin(p * 5 + i) + ') scale(' + (0.8 + 0.8 * p) + ')');
      el.setAttribute('opacity', Math.min(1, p * 6) * (1 - p));
    });
  }

  // Door scene: someone books the free room from its door sign,
  // and the sign, the agenda and the lobby list all turn at once.
  var DOOR_MS = 6000;
  function drawDoor(ms) {
    var $ = function (s) { return document.querySelectorAll('#panel-door ' + s); };
    var t = ms % DOOR_MS / 1000;
    var tap = part(t, 1, 1.7);
    var flip = part(t, 1.5, 2);
    var grow = part(t, 1.7, 2.4);
    grow = grow * grow * (3 - 2 * grow);
    var ring = part(t, 1.9, 2.9);
    var tapEl = $('.door-tap')[0];
    tapEl.setAttribute('r', 30 + 80 * tap);
    tapEl.setAttribute('opacity', t < 1 ? 0 : 1 - tap);
    $('.door-free')[0].setAttribute('opacity', 1 - flip);
    $('.door-busy').forEach(function (el) { el.setAttribute('opacity', flip); });
    $('.door-book')[0].setAttribute('opacity', grow);
    $('.door-block')[0].setAttribute('height', 20 + 80 * grow);
    $('.door-bar')[0].setAttribute('width', 20 + 180 * part(t, 2.4, 6));
    show($('.door-st'), flip < 0.5 ? 0 : 1);
    $('.door-dot')[0].setAttribute('fill', flip < 0.5 ? '#2bd88a' : '#ff4d5e');
    $('.door-ring')[0].setAttribute('r', 30 + 60 * ring);
    $('.door-ring')[0].setAttribute('opacity', ring > 0 && ring < 1 ? 1 - ring : 0);
  }

  // Plugin scenes share a 6-second clock, like the ones above.
  var PLUGIN_MS = 6000;
  function fade(list, p) {
    list[0].setAttribute('opacity', 1 - p);
    list[1].setAttribute('opacity', p);
  }
  function pulse(p) { return p > 0 && p < 1 ? Math.sin(p * Math.PI) : 0; }
  function scaleAt(el, x, y, k) {
    el.setAttribute('transform', 'translate(' + x + ' ' + y + ') scale(' + k + ') translate(' + -x + ' ' + -y + ')');
  }

  // Queue: the kiosk prints a ticket, the wall calls the next number,
  // and the phone in the visitor's hand counts down.
  function drawQueue(ms) {
    var $ = function (s) { return document.querySelectorAll('#panel-queue ' + s); };
    var t = ms % PLUGIN_MS / 1000;
    $('.q-ticket')[0].setAttribute('transform', 'translate(0 ' + (ease(part(t, 0.2, 1.1)) - 1) * 330 + ')');
    $('.q-scan')[0].setAttribute('opacity', pulse(part(t, 0.9, 1.7)));
    var call = part(t, 2.2, 2.6);
    fade($('.q-num'), call);
    fade($('.q-desk'), call);
    $('.q-flash')[0].setAttribute('opacity', 0.3 * pulse(part(t, 2.2, 3.2)));
    var ring = part(t, 2.2, 3);
    $('.q-ring')[0].setAttribute('r', 40 + 60 * ring);
    $('.q-ring')[0].setAttribute('opacity', ring > 0 && ring < 1 ? 1 - ring : 0);
    var shift = ease(part(t, 2.4, 3));
    $('.q-rows')[0].setAttribute('transform', 'translate(0 ' + 140 * shift + ')');
    $('.q-new')[0].setAttribute('opacity', shift);
    $('.q-old')[0].setAttribute('opacity', 1 - shift);
    var now = part(t, 2.6, 3);
    fade($('.q-ahead'), now);
    fade($('.q-wait'), now);
    $('.q-prog')[0].setAttribute('width', 130 + 70 * ease(part(t, 2.6, 3.2)));
  }

  // Menu: a dish sells out, gets stamped and leaves the board by itself.
  function drawMenu(ms) {
    var $ = function (s) { return document.querySelectorAll('#panel-menu ' + s); };
    var t = ms % PLUGIN_MS / 1000;
    var stamp = part(t, 1, 1.4), gone = part(t, 2.2, 2.8);
    $('.m-stamp')[0].setAttribute('opacity', Math.min(stamp, 1 - gone));
    scaleAt($('.m-stamp')[0], 520, 460, 1.6 - 0.6 * ease(stamp));
    $('.m-out')[0].setAttribute('opacity', 1 - gone);
    var up = ease(part(t, 2.6, 3.2));
    $('.m-up').forEach(function (el) { el.setAttribute('transform', 'translate(0 ' + -105 * up + ')'); });
    scaleAt($('.m-badge')[0], 690, 1180, 1 + 0.06 * Math.sin(2 * Math.PI * t / 1.5));
    $('.m-scan')[0].setAttribute('opacity', pulse(part(t, 3.4, 4.2)));
  }

  // Flights: the split-flap board rolls into place, then one flight slips.
  var FLAPS = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789';
  function drawAir(ms) {
    var $ = function (s) { return document.querySelectorAll('#panel-airport ' + s); };
    var t = ms % PLUGIN_MS / 1000;
    $('.fl').forEach(function (el, i) {
      var col = i % 21, settle = 0.25 + col * 0.035 + Math.floor(i / 21) * 0.12;
      var target = el.getAttribute('data-c');
      var late = el.getAttribute('data-b');
      if (late && t > 3.6) {
        target = late;
        settle = 3.9 + col * 0.06;
      }
      var c = t < settle && (target !== ' ' || t < 0.25) ? FLAPS[Math.floor(t * 14 + i * 7) % 36] : target.trim();
      if (el.textContent !== c) el.textContent = c;
    });
    fade($('.f-st'), part(t, 4.1, 4.4));
    var blink = 0.6 + 0.4 * Math.cos(2 * Math.PI * t / 1.2);
    $('.f-blink').forEach(function (el) { el.setAttribute('opacity', blink); });
  }

  // QR Hub: the wall invites, the phone fills in the form, the count goes up.
  function drawLead(ms) {
    var $ = function (s) { return document.querySelectorAll('#panel-lead ' + s); };
    var t = ms % PLUGIN_MS / 1000;
    $('.k-scan')[0].setAttribute('opacity', pulse(part(t, 0.2, 1)));
    $('.k-type')[0].setAttribute('width', 120 * part(t, 0.9, 1.5));
    $('.k-type')[1].setAttribute('width', 300 * part(t, 1.6, 2.6));
    $('.k-check')[0].setAttribute('opacity', part(t, 2.8, 3));
    var tap = part(t, 3.2, 3.8);
    $('.k-tap')[0].setAttribute('r', 30 + 70 * tap);
    $('.k-tap')[0].setAttribute('opacity', t < 3.2 ? 0 : 1 - tap);
    $('.k-done')[0].setAttribute('opacity', part(t, 3.6, 4));
    fade($('.k-count'), part(t, 3.8, 4.1));
  }

  // Weather: it warms up past 28 degrees and the rule swaps the promotion.
  function drawWeather(ms) {
    var $ = function (s) { return document.querySelectorAll('#panel-weather ' + s); };
    var t = ms % PLUGIN_MS / 1000;
    var temp = 26 + 3 * ease(part(t, 0.4, 2.6));
    var label = Math.floor(temp) + '°';
    var tempEl = $('.h-temp')[0];
    if (tempEl.textContent !== label) tempEl.textContent = label;
    var top = 830 - (temp - 20) * 43.75;
    $('.h-merc')[0].setAttribute('y', top);
    $('.h-merc')[0].setAttribute('height', 830 - top);
    var on = part(t, 2, 2.5);
    $('.h-warm')[0].setAttribute('opacity', 1 - on);
    $('.h-cold')[0].setAttribute('opacity', on);
    $('.h-on')[0].setAttribute('opacity', on);
    fade($('.h-st'), on);
    $('.h-sun')[0].setAttribute('transform', 'rotate(' + t * 10 + ')');
  }

  // AI Studio: type a prompt, the picture comes into focus, and lands
  // in the playlist in both shapes.
  function drawAI(ms) {
    var $ = function (s) { return document.querySelectorAll('#panel-ai ' + s); };
    var t = ms % PLUGIN_MS / 1000;
    $('.i-type')[0].setAttribute('width', 1160 * part(t, 0.1, 1.5));
    $('.i-go')[0].setAttribute('fill', t > 1.5 && t < 1.8 ? '#a693ff' : '#7a5cff');
    var gen = ease(part(t, 1.8, 3.6)), wide = ease(part(t, 3.9, 4.6));
    $('.i-prog')[0].setAttribute('width', 916 * gen);
    $('.i-bar').forEach(function (el) { el.setAttribute('opacity', 1 - part(t, 3.6, 3.9)); });
    var show = $('.i-show'), blur = $('.i-blur');
    show[1].setAttribute('opacity', part(t, 1.8, 2.2));
    blur[1].setAttribute('stdDeviation', 40 * (1 - gen));
    show[0].setAttribute('opacity', part(t, 3.9, 4.3));
    blur[0].setAttribute('stdDeviation', 30 * (1 - wide));
    $('.i-chip').forEach(function (el, i) {
      el.setAttribute('fill', (i === 0 && t > 1.5) || (i === 1 && t > 3.9) ? '#7a5cff' : '#1d1f38');
    });
    $('.i-toast')[0].setAttribute('opacity', part(t, 3.7, 4));
  }

  // Hours: at 19:30 the shop window turns from Open to Closed
  // and points the way to the pharmacy on duty tonight.
  function hhmm(min) {
    var h = Math.floor(min / 60) % 24, m = Math.floor(min % 60);
    return h + ':' + (m < 10 ? '0' : '') + m;
  }
  function setText(el, text) {
    if (el.textContent !== text) el.textContent = text;
  }
  function drawHours(ms) {
    var $ = function (s) { return document.querySelectorAll('#panel-hours ' + s); };
    var t = ms % PLUGIN_MS / 1000;
    setText($('.o-clock')[0], hhmm(19 * 60 + 28 + Math.min(4, Math.floor(t / 1.2))));
    var p = part(t, 2.4, 2.9);
    $('.o-open').forEach(function (el) { el.setAttribute('opacity', 1 - p); });
    $('.o-closed').forEach(function (el) { el.setAttribute('opacity', p); });
  }

  // Energy: the screens dim after sunset, go to standby at closing time,
  // and the operator console counts what was saved.
  function drawEco(ms) {
    var $ = function (s) { return document.querySelectorAll('#panel-eco ' + s); };
    var t = ms % PLUGIN_MS / 1000;
    var min = t < 2 ? 17 * 60 + 30 + 6 * t : t < 4 ? 17 * 60 + 42 + 69 * (t - 2) : 20 * 60;
    var dim = part(t, 2, 2.6), off = part(t, 4, 4.4);
    $('.g-dim').forEach(function (el) { el.setAttribute('opacity', 0.55 * dim); });
    $('.g-off').forEach(function (el) { el.setAttribute('opacity', off); });
    setText($('.g-pct')[0], dim < 0.5 ? '100%' : '30%');
    $('.g-pct')[0].setAttribute('opacity', 1 - off);
    $('.g-sb')[0].setAttribute('opacity', off);
    var kwh = 380 + Math.round(32 * ease(part(t, 4.2, 5.6)));
    setText($('.g-kwh')[0], kwh + ' kWh');
    setText($('.g-eur')[0], '€ ' + Math.round(kwh * 0.25));
    setText($('.g-co2')[0], Math.round(kwh * 0.27) + ' kg CO₂');
    setText($('.g-clock')[0], hhmm(min));
  }

  // Animated scenes run on their own clock, which stops while paused.
  var DRAW = { retail: drawShop, radio: drawRadio, wayfinder: drawWay, door: drawDoor, menu: drawMenu, queue: drawQueue, airport: drawAir, lead: drawLead, weather: drawWeather, hours: drawHours, eco: drawEco, ai: drawAI };
