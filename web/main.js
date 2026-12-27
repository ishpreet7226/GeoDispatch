import { stops, vehicles, estimate, distance } from './city.js';
import { icon, escape as esc } from './icons.js';
import { setMap, adjustMap } from './map.js';

const $ = (s) => document.querySelector(s);
const modal = $('#modal'),
  panel = $('#panel');
document.querySelectorAll('i[data-icon]').forEach((el) => (el.outerHTML = icon(el.dataset.icon)));
const plan = { from: 'plaza', to: 'mall', vehicle: 'standard', stop: 'plaza' };
const labels = {
  pending: 'Finding a driver',
  accepted: 'Driver assigned',
  in_progress: 'On the way',
  completed: 'Trip complete',
  cancelled: 'Ride cancelled',
  unmatched: 'No driver found',
};
const active = (ride) => ['pending', 'accepted', 'in_progress'].includes(ride?.status);
let state = { user: null, rides: [], offers: [] },
  screen = 'rider',
  receipt = null,
  busy = false,
  sequence = 0,
  previous = '',
  notifyTimer,
  bookingKey = null;
const money = (value) => '₹' + value;
const button = (action, text, cls = '', extra = '') =>
  '<button type="button" class="' +
  cls +
  '" data-action="' +
  action +
  '" ' +
  extra +
  '>' +
  text +
  '</button>';
const badge = (label) => '<span class="badge">' + label + '</span>';
const close = () => modal.close();
const routeNames = (q) => esc(stops[q.from].name) + ' → ' + esc(stops[q.to].name);
const timeStamp = (t) =>
  new Date(t).toLocaleString('en-IN', {
    day: 'numeric',
    month: 'short',
    hour: 'numeric',
    minute: '2-digit',
    timeZone: 'Asia/Kolkata',
  });
function notify(text) {
  const el = $('#notice');
  el.textContent = text;
  el.hidden = false;
  clearTimeout(notifyTimer);
  notifyTimer = setTimeout(() => (el.hidden = true), 5200);
}
function dialog(title, html) {
  modal.innerHTML =
    '<div class="dialog-title"><h2>' +
    title +
    '</h2>' +
    button('close', icon('x'), 'plain', 'aria-label="Close"') +
    '</div>' +
    html;
  if (!modal.open) modal.showModal();
  modal.querySelector('input')?.focus();
}
function errorMessage(message) {
  if (modal.open) {
    let box = modal.querySelector('.error');
    if (!box) {
      box = document.createElement('p');
      box.className = 'error';
      box.role = 'alert';
      modal.append(box);
    }
    box.textContent = message;
  } else notify(message);
}
async function api(path, data) {
  const res = await fetch('/api/' + path, {
    method: data ? 'POST' : 'GET',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(data),
    signal: AbortSignal.timeout(15000),
  });
  const payload = await res.json();
  if (!res.ok) throw new Error(payload.error);
  return payload;
}
async function refresh(force = false) {
  const n = ++sequence;
  const next = await api('state');
  if (n !== sequence) return;
  const old = state.rides.find(active);
  if (next.user?.id !== state.user?.id) {
    screen = next.user?.role || 'rider';
    receipt = null;
    if (next.user?.stop) plan.stop = next.user.stop;
  } else if (old && !next.rides.some(active) && !next.offers.length) receipt = old.id;
  if (next.offers.length && !state.offers.length) receipt = null;
  state = next;
  const signature = JSON.stringify(state);
  if (force || signature !== previous) {
    previous = signature;
    render();
  }
}
async function perform(fn) {
  if (busy) return;
  sequence++;
  busy = true;
  document.body.setAttribute('aria-busy', 'true');
  try {
    await fn();
    await refresh(true);
  } catch (e) {
    errorMessage(e.name === 'TypeError' ? 'Connection interrupted. Please retry.' : e.message);
    await refresh().catch(() => {});
  } finally {
    busy = false;
    document.body.removeAttribute('aria-busy');
    // A booking or availability change can turn an idle page into a live one.
    schedulePoll();
  }
}
function field(key, readOnly = false, override = plan[key]) {
  const stop = stops[override],
    title = key === 'from' ? 'Pickup' : key === 'to' ? 'Drop-off' : 'Your location';
  const inner =
    '<span class="dot ' +
    key +
    '"></span><span><small>' +
    title +
    '</small><strong>' +
    esc(stop.name) +
    '</strong></span>';
  return readOnly
    ? '<div class="field">' + inner + '</div>'
    : button('choose', inner, 'field', 'data-key="' + key + '"');
}
function fields(q = plan, readOnly = false) {
  return (
    '<div class="fields ' +
    (readOnly ? 'fixed' : '') +
    '">' +
    field('from', readOnly, q.from) +
    field('to', readOnly, q.to) +
    (readOnly ? '' : button('swap', icon('swap'), 'swap', 'aria-label="Swap pickup and drop-off"')) +
    '</div>'
  );
}
const carArt = (k) => '<img src="/' + k + '.svg" width="84" height="48" alt="">';
function summary(q) {
  $('#summary').innerHTML = q
    ? '<span>' +
      icon('route') +
      q.km.toFixed(1) +
      ' km</span><span>' +
      icon('clock') +
      q.minutes +
      ' min</span>'
    : '';
}
function planRide() {
  setMap(plan.from, plan.to);
  summary(estimate(plan.from, plan.to, plan.vehicle));
  const cards = Object.entries(vehicles)
    .map(([k, v]) => {
      const q = estimate(plan.from, plan.to, k);
      return button(
        'vehicle',
        carArt(k) +
          '<span class="description"><strong>' +
          v.name +
          ' <span class="seats">' +
          icon('person') +
          v.seats +
          '</span></strong><small>' +
          v.description +
          '</small></span><b>' +
          money(q.fare) +
          '</b>',
        'vehicle',
        'data-key="' + k + '" aria-pressed="' + (k === plan.vehicle) + '"',
      );
    })
    .join('');
  const demo = !state.user || state.user.demo;
  return (
    '<div class="section-title"><h1>Plan your ride</h1>' +
    (demo ? button('about', 'Demo ' + icon('info'), 'demo') : '') +
    '</div>' +
    fields() +
    '<div class="section-title"><h3>Choose a ride</h3></div><div class="vehicles">' +
    cards +
    '</div>' +
    '<div class="payment">' +
    icon('cash') +
    ' Cash <span>Pay at drop-off</span></div>' +
    button(
      'book',
      (demo ? 'Book demo ride' : 'Request ' + vehicles[plan.vehicle].name) + icon('arrow'),
      'primary',
    ) +
    (demo
      ? button('auth', 'Sign in for live rides', 'link center')
      : '<p class="hint">Your driver will see both meeting points.</p>')
  );
}
function drive() {
  const user = state.user;
  const online = user?.role === 'driver' && user.online;
  const offer = state.offers[0];
  const here = online ? user.stop : plan.stop;
  if (offer) {
    const q = offer.quote;
    setMap(q.from, q.to, 'offer', here);
    summary(q);
    return (
      '<div class="section-title"><h1>Ride offer</h1>' +
      badge('Online') +
      '</div><p>' +
      offer.distance.toFixed(1) +
      ' km to pickup · ' +
      vehicles[q.vehicle].name +
      '</p>' +
      fields(q, true) +
      '<div class="payment">' +
      icon('cash') +
      ' Cash <b>' +
      money(q.fare) +
      '</b></div>' +
      button('accept', 'Accept ride' + icon('arrow'), 'primary', 'data-id="' + offer.id + '"') +
      button('decline', 'Decline', 'link center', 'data-id="' + offer.id + '"')
    );
  }
  setMap(here, null, online ? 'online' : 'offline');
  summary(null);
  const ready = user?.role === 'driver';
  return (
    '<div class="section-title"><h1>' +
    (online ? 'You’re online' : ready ? 'Go online' : 'Drive with us') +
    '</h1>' +
    (ready ? badge(vehicles[user.vehicle].name) : '') +
    '</div>' +
    '<p>' +
    (online
      ? 'Waiting for nearby requests. Keep this page open to stay available.'
      : 'Choose your meeting point in Chandigarh. Go online to receive and accept ride requests.') +
    '</p>' +
    '<div class="fields single">' +
    field('stop', online, here) +
    '</div>' +
    (ready
      ? '<div class="payment">' +
        icon('cash') +
        ' Last 40 trips <b>' +
        money(state.rides.reduce((n, r) => n + (r.paid || 0), 0)) +
        '</b></div>' +
        button(
          online ? 'offline' : 'online',
          online ? 'Go offline' : 'Go online' + icon('arrow'),
          'primary',
        )
      : button('driver-register', 'Create driver account' + icon('arrow'), 'primary') +
        button('driver-login', 'Driver sign in', 'link center'))
  );
}
function trip(r) {
  const q = r.quote,
    demo = state.user.demo,
    driver = state.user.role === 'driver';
  const live = active(r);
  setMap(q.from, q.to, 'trip', r.status === 'accepted' ? r.driverStop : null);
  summary(q);
  let text = '';
  if (r.status === 'pending')
    text = 'Nearby drivers have up to two minutes to accept. You can cancel while you wait.';
  if (r.status === 'unmatched')
    text = 'No driver accepted within two minutes. Try another vehicle or book again later.';
  if (r.status === 'accepted')
    text = demo
      ? 'This is a simulation. Start the trip when you’re ready.'
      : driver
        ? 'Meet your rider at the pickup point before starting.'
        : 'Meet your driver at the pickup point. They’ll start the trip.';
  if (r.status === 'in_progress')
    text = demo
      ? 'Finish the simulated trip to view your receipt.'
      : driver
        ? 'Finish the trip when you reach the drop-off.'
        : 'Your driver will finish the trip at your destination.';
  if (r.status === 'completed')
    text = demo
      ? 'Demo receipt · No payment is due.'
      : driver
        ? 'Collect the fare in cash from your rider.'
        : 'Pay your driver in cash.';
  if (r.status === 'cancelled') text = 'There is no charge for this trip.';
  let controls = '';
  if (demo || driver) {
    if (r.status === 'accepted')
      controls += button('start', demo ? 'Start demo trip' : 'Start trip', 'primary');
    if (r.status === 'in_progress')
      controls += button('finish', demo ? 'Finish demo trip' : 'Finish trip', 'primary');
  }
  if (['pending', 'accepted'].includes(r.status))
    controls += button('cancel', 'Cancel ride', 'link center danger');
  if (r.status === 'completed' && !driver) {
    controls +=
      '<div class="stars" aria-label="Rate trip">' +
      [1, 2, 3, 4, 5]
        .map((n) =>
          button(
            'rate',
            icon('star'),
            r.rating >= n ? 'lit' : '',
            'data-key="' + n + '" aria-label="' + n + ' stars"',
          ),
        )
        .join('') +
      '</div>';
  }
  if (!live) controls += button('home', driver ? 'Back to driving' : 'Plan another ride', 'primary');
  return (
    '<div class="section-title"><h1>' +
    labels[r.status] +
    '</h1>' +
    (demo ? badge('Demo') : '') +
    '</div><p>' +
    text +
    '</p>' +
    fields(q, true) +
    '<div class="ride-info">' +
    carArt(q.vehicle) +
    '<div><strong>' +
    esc(r.partner || vehicles[q.vehicle].name) +
    '</strong><small>' +
    vehicles[q.vehicle].name +
    ' · ' +
    timeStamp(r.created) +
    '</small></div></div>' +
    '<div class="payment">' +
    icon('cash') +
    (live ? 'Cash fare' : r.paid ? 'Total fare' : 'Total') +
    '<b>' +
    money(live ? q.fare : r.paid || 0) +
    '</b></div>' +
    controls
  );
}
function render() {
  const user = state.user;
  $('#account').innerHTML =
    user && !user.demo
      ? button(
          'profile',
          icon('person') + '<span>' + esc(user.name) + '</span>' + icon('down'),
          'profile',
          'aria-label="Account"',
        )
      : button('auth', 'Sign in', 'signin');
  const current = state.rides.find(active) || state.rides.find((r) => r.id === receipt);
  if (current) screen = user.role;
  for (const el of document.querySelectorAll('nav button'))
    el.setAttribute('aria-pressed', el.dataset.action === screen);
  panel.innerHTML = current ? trip(current) : screen === 'driver' ? drive() : planRide();
}
function choose(key) {
  const list = (filter) =>
    Object.values(stops)
      .filter((s) => (s.name + ' ' + s.detail).toLowerCase().includes(filter.toLowerCase()))
      .map((s) =>
        button(
          'stop',
          icon('pin') +
            '<span><strong>' +
            s.name +
            '</strong><small>' +
            s.detail +
            '</small></span>' +
            (plan[key] === s.id ? icon('check') : ''),
          'place',
          'data-key="' + key + '" data-id="' + s.id + '"',
        ),
      )
      .join('') || '<p>No matching stop. Try a sector number.</p>';
  dialog(
    key === 'from' ? 'Choose pickup' : key === 'to' ? 'Choose drop-off' : 'Where are you?',
    '<label class="search">' +
      icon('search') +
      '<input type="search" placeholder="Search places or sectors" aria-label="Search places or sectors"></label>' +
      button('locate', icon('locate') + ' Find nearest stop', 'link', 'data-key="' + key + '"') +
      '<div class="stops">' +
      list('') +
      '</div>',
  );
  modal.querySelector('input').oninput = (e) =>
    (modal.querySelector('.stops').innerHTML = list(e.target.value));
}
function pick(key, id) {
  if (key !== 'stop') {
    const other = key === 'from' ? 'to' : 'from';
    if (plan[other] === id) plan[other] = plan[key];
  }
  plan[key] = id;
  close();
  render();
}
function locate(key) {
  if (!navigator.geolocation) return errorMessage('Location is unavailable. Choose a meeting point.');
  const input = modal.querySelector('input');
  navigator.geolocation.getCurrentPosition(
    ({ coords }) => {
      if (!modal.open || modal.querySelector('input') !== input) return;
      const here = { lat: coords.latitude, lng: coords.longitude };
      const nearest = Object.values(stops).sort((a, b) => distance(here, a) - distance(here, b))[0];
      if (distance(here, nearest) > 8)
        return errorMessage('Outside the service area. Choose a Chandigarh stop.');
      pick(key, nearest.id);
      notify('Nearest stop: ' + nearest.name);
    },
    () => errorMessage('Unable to get location. Choose a stop manually.'),
    { timeout: 8000 },
  );
}
function auth(mode, role) {
  const reg = mode === 'register';
  dialog(
    reg ? 'Create account' : 'Sign in',
    '<div class="tabs">' +
      ['rider', 'driver']
        .map((k) =>
          button(
            'role',
            k === 'driver' ? 'Driver' : 'Rider',
            '',
            'data-key="' + k + '" aria-pressed="' + (role === k) + '"',
          ),
        )
        .join('') +
      '</div>' +
      '<form id="authForm">' +
      (reg
        ? '<label>Full name<input name="name" minlength="2" maxlength="60" required autocomplete="name"></label>'
        : '') +
      '<label>Email<input name="email" type="email" autocomplete="email" required></label><label>Password<input name="password" type="password" autocomplete="' +
      (reg ? 'new-password' : 'current-password') +
      '" placeholder="At least 8 characters" required minlength="8" maxlength="72"></label>' +
      (reg && role === 'driver'
        ? '<label>Vehicle<select name="vehicle">' +
          Object.entries(vehicles)
            .map(
              ([key, v]) =>
                '<option value="' + key + '">' + v.name + ' · ' + v.description + '</option>',
            )
            .join('') +
          '</select></label>'
        : '') +
      '<button class="primary">' +
      (reg ? 'Create account' : 'Sign in') +
      icon('arrow') +
      '</button></form>' +
      button('toggle', reg ? 'Already registered? Sign in' : 'New here? Create account', 'link center'),
  );
  modal
    .querySelectorAll('[data-action="role"]')
    .forEach((el) => (el.onclick = () => auth(mode, el.dataset.key)));
  modal.querySelector('[data-action="toggle"]').onclick = () => auth(reg ? 'login' : 'register', role);
  $('#authForm').onsubmit = (e) => {
    e.preventDefault();
    const data = { ...Object.fromEntries(new FormData(e.currentTarget)), role };
    perform(async () => {
      await api(mode, data);
      close();
    });
  };
}
function history() {
  if (!state.rides.length)
    return dialog(
      'Activity',
      '<p>Your trip history will appear here after your first request.</p>' +
        button('home', 'Back to map', 'primary'),
    );
  dialog(
    'Activity',
    '<div class="history">' +
      state.rides
        .map((r) =>
          button(
            'receipt',
            '<span><strong>' +
              routeNames(r.quote) +
              '</strong><small>' +
              timeStamp(r.created) +
              ' · ' +
              labels[r.status] +
              '</small></span><b>' +
              money(r.paid ?? (active(r) ? r.quote.fare : 0)) +
              '</b>' +
              icon('chevron'),
            'place',
            'data-id="' + r.id + '"',
          ),
        )
        .join('') +
      '</div>',
  );
}
function book() {
  const signature = JSON.stringify(plan);
  if (bookingKey?.signature !== signature) bookingKey = { signature, key: crypto.randomUUID() };
  perform(async () => {
    if (!state.user) await api('demo', {});
    await api('book', { ...plan, key: bookingKey.key });
    bookingKey = null;
    receipt = null;
  });
}
function switchScreen(next) {
  if (state.user && !state.user.demo && state.user.role !== next) {
    return dialog(
      'Switch account',
      '<p>Sign out and use a ' +
        next +
        ' account to continue.</p>' +
        button('signout', 'Sign out', 'primary'),
    );
  }
  screen = next;
  receipt = null;
  close();
  render();
}
document.addEventListener('click', (e) => {
  if (busy) return;
  const pointer = e.target.closest('[data-stop]');
  if (pointer) return pick(screen === 'driver' ? 'stop' : 'to', pointer.dataset.stop);
  const target = e.target.closest('[data-action]');
  if (!target) return;
  const { action, key, id } = target.dataset;
  const current = state.rides.find(active) || state.rides.find((r) => r.id === receipt);
  switch (action) {
    case 'fit':
    case 'zoom-in':
    case 'zoom-out':
      return adjustMap(action);
    case 'home':
      return switchScreen(state.user?.role || 'rider');
    case 'driver':
    case 'rider':
      if (state.user?.demo && state.rides.some(active) && action === 'driver')
        return notify('Finish or cancel the demo ride first.');
      return switchScreen(action);
    case 'profile':
      return dialog(
        'Account',
        '<h3>' +
          esc(state.user.name) +
          '</h3><p>' +
          (state.user.role === 'driver' ? 'Driver' : 'Rider') +
          '</p>' +
          button('signout', 'Sign out' + icon('logout'), 'primary'),
      );
    case 'auth':
      return auth('login', screen);
    case 'driver-login':
      return auth('login', 'driver');
    case 'driver-register':
      return auth('register', 'driver');
    case 'signout':
      return perform(async () => {
        await api('logout', {});
        close();
      });
    case 'history':
      return history();
    case 'receipt':
      if (state.rides.some(active) && !active(state.rides.find((r) => r.id === id))) {
        const r = state.rides.find((r) => r.id === id);
        return dialog(
          labels[r.status],
          fields(r.quote, true) +
            '<p>' +
            timeStamp(r.created) +
            ' · ' +
            money(r.paid || 0) +
            '</p>' +
            button('close', 'Back to ride', 'primary'),
        );
      }
      receipt = id;
      close();
      render();
      return;
    case 'choose':
      return choose(key);
    case 'stop':
      return pick(key, id);
    case 'locate':
      return locate(key);
    case 'close':
      return close();
    case 'swap':
      [plan.from, plan.to] = [plan.to, plan.from];
      break;
    case 'vehicle':
      plan.vehicle = key;
      break;
    case 'about':
      return dialog(
        'Demo rides',
        '<p>Try a simulated ride with a private demo driver. No real car is sent and no payment is due. Sign in to request a ride from a live driver.</p><p>The map shows approximate routes between Chandigarh meeting points.</p>' +
          button('close', 'Got it', 'primary'),
      );
    case 'book':
      return book();
    case 'online':
    case 'offline':
      return perform(() => api('availability', { online: action === 'online', stop: plan.stop }));
    case 'cancel':
      return dialog(
        'Cancel this ride?',
        '<p>There is no cancellation charge.</p>' +
          button('confirm', 'Cancel ride', 'primary', 'data-id="' + current.id + '"') +
          button('close', 'Keep ride', 'link center'),
      );
    case 'confirm':
    case 'start':
    case 'finish':
    case 'accept':
    case 'decline':
    case 'rate':
      return perform(async () => {
        await api('ride', {
          id: id || current.id,
          action: action === 'confirm' ? 'cancel' : action,
          rating: Number(key),
        });
        close();
        if (action === 'rate') notify('Rating saved.');
      });
    default:
      return;
  }
  render();
});
let lastBeat = 0;
async function poll() {
  if (busy || document.hidden) return;
  try {
    if (state.user?.online && Date.now() - lastBeat > 14000) {
      lastBeat = Date.now();
      await api('availability', { heartbeat: true });
    }
    await refresh();
    if ($('#notice').dataset.connection) {
      $('#notice').hidden = true;
      delete $('#notice').dataset.connection;
    }
  } catch {
    if (!previous) render();
    if (!$('#notice').dataset.connection) {
      notify('Connection lost. Reconnecting…');
      clearTimeout(notifyTimer);
      $('#notice').dataset.connection = 'lost';
    }
  }
}
let pollTimer;
function schedulePoll() {
  clearTimeout(pollTimer);
  pollTimer = setTimeout(loop, state.user?.online || state.rides.some(active) ? 2400 : 12000);
}
async function loop() {
  clearTimeout(pollTimer);
  await poll();
  schedulePoll();
}
document.addEventListener('visibilitychange', loop);
loop();
