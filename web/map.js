import { stops, route } from './city.js';
import { escape } from './icons.js';

const canvas = document.querySelector('#canvas');
const W = 155,
  H = 137,
  theta = -0.211;
function project(x, y) {
  return [
    x * W * Math.cos(theta) - y * H * Math.sin(theta),
    x * W * Math.sin(theta) + y * H * Math.cos(theta),
  ];
}

function streets() {
  const lines = ['', ''];
  for (let x = -16; x < 28; x++) {
    lines[0] += 'M' + x * W + ' -2300v6000';
    lines[1] += 'M-2700 ' + x * H + 'h7200';
  }
  const roads = lines.join('');
  const mainRoads = 'M-2500 411h6800M-2500 822h6800M620 -2400v6400M1085 -2400v6400M-2500 1096h6800';
  let roundabouts = '',
    blocks = '',
    labels = '';
  for (let y = -3; y < 14; y++)
    for (let x = -4; x < 16; x++) {
      if ((x + y) % 2 === 1) roundabouts += '<circle r="7.5" cx="' + x * W + '" cy="' + y * H + '"/>';
      const k = Math.abs(x * 31 + y * 13 + x * y);
      if (k % 6 === 0 || k % 11 === 0)
        blocks +=
          '<rect rx="7" x="' +
          (x * W + 12) +
          '" y="' +
          (y * H + 10) +
          '" width="59" height="49" fill="#cae6c8"/>';
      if (k % 7 === 3)
        blocks +=
          '<rect rx="5" x="' +
          (x * W + 87) +
          '" y="' +
          (y * H + 81) +
          '" width="52" height="37" fill="#c6e3bd"/>';
    }
  const sectors = [
    [1, 2, 14],
    [2, 2, 15],
    [3, 2, 16],
    [4, 2, 9],
    [5, 2, 8],
    [6, 2, 7],
    [7, 2, 26],
    [2, 3, 23],
    [3, 3, 22],
    [4, 3, 17],
    [5, 3, 18],
    [6, 3, 19],
    [1, 4, 24],
    [2, 4, 36],
    [3, 4, 21],
    [4, 4, 20],
    [5, 4, 27],
    [6, 4, 28],
    [7, 4, 29],
    [1, 5, 37],
    [2, 5, 35],
    [3, 5, 34],
    [4, 5, 33],
    [5, 5, 32],
    [6, 5, 30],
    [2, 6, 43],
    [3, 6, 44],
    [4, 6, 45],
    [5, 6, 46],
    [6, 6, 31],
    [2, 7, 52],
    [3, 7, 51],
    [4, 7, 50],
  ];
  for (const [x, y, n] of sectors) {
    labels += '<text x="' + (x + 0.5) * W + '" y="' + (y + 0.5) * H + '">SECTOR ' + n + '</text>';
  }
  const placeLabels = [
    [1.35, 2.5, 'Panjab University'],
    [3.5, 1.42, 'Leisure Valley'],
    [7.66, 1.1, 'Sukhna Lake'],
    [3.4, 2.41, 'Rose Garden'],
    [6.6, 7.34, 'Japanese Garden'],
    [8.15, 5.8, 'Industrial Area'],
    [8.7, 3.4, 'Manimajra'],
    [4.4, 6.38, 'Terraced Garden'],
    [1.1, 6.75, 'Sector 42 Lake'],
    [7.9, 2.42, 'Golf Club'],
    [5.55, 1.27, 'Rock Garden'],
  ];
  const places = placeLabels
    .map(([x, y, name]) => {
      const [a, b] = project(x, y);
      return (
        '<text x="' +
        a +
        '" y="' +
        b +
        '" fill="' +
        (name.includes('Lake')
          ? '#4787af'
          : name.includes('Area') || name === 'Manimajra'
            ? '#788487'
            : '#53926a') +
        '">' +
        name +
        '</text>'
      );
    })
    .join('');
  return `<defs>
  <pattern id="blocks" width="155" height="137" patternUnits="userSpaceOnUse">
    <rect width="155" height="137" fill="#e8ebe7"/>
    <path d="M8 36H68V12M0 67H155M81 0V98H50V137M110 137V69M98 0V41H155M0 110H50M28 67V0M122 0V28H155M79 118H155" fill="none" stroke="#fbfcf9" stroke-width="3.8"/>
    <path d="M42 52H68M11 54H28M18 80V99H40M92 53H139M66 72V86H45M121 79H139V101M65 110V128" stroke="#dfe4de" fill="none" stroke-width="7"/>
  </pattern>
  <filter id="shadow" x="-60%" y="-80%" width="220%" height="275%"><feDropShadow dx="0" dy="2" stdDeviation="3" flood-color="#193a32" flood-opacity=".18"/></filter>
  </defs>
  <g transform="rotate(${(theta * 180) / Math.PI})">
    <rect x="-2800" y="-2300" width="7400" height="5900" fill="url(#blocks)"/>
    ${blocks}
    <g fill="#c1e4bf">
    <rect x="480" y="304" width="125" height="94" rx="15"/>
    <path d="M316 148h143v105l-34 12H317ZM800 156h118v98H790zM632 833h114v86H633zM960 968h106v102H940z"/>
    <path d="M1084 388Q1190 333 1145 219T1330 211L1300 332L1135 409Z"/>
    <path d="M230 0Q475 85 429 210T586 388Q634 397 506 545T436 714Q536 782 443 924T257 1130" stroke="#c6e4c4" stroke-width="34" fill="none"/>
    </g>
    <g fill="none" stroke-linecap="round"><path d="${roads}" stroke="#d9dfd8" stroke-width="11"/><path d="${roads}" stroke="#fff" stroke-width="8"/><path d="${mainRoads}" stroke="#d6dcd4" stroke-width="15"/><path d="${mainRoads}" stroke="#fff" stroke-width="12"/>
    <path d="M-50 1360Q358 1023 517 1002T974 888Q1268 791 1371 529T1551 -180" stroke="#d7ded7" stroke-width="17"/><path d="M-50 1360Q358 1023 517 1002T974 888Q1268 791 1371 529T1551 -180" stroke="#fffdf6" stroke-width="13"/>
    <path d="M1710 -110 Q1445 380 1468 550T1400 800T1446 1300M1432 726Q1192 1037 780 1150T-240 1330" stroke="#aab7b9" stroke-width="5"/><path d="M1710 -110 Q1445 380 1468 550T1400 800T1446 1300M1432 726Q1192 1037 780 1150T-240 1330" stroke="white" stroke-dasharray="6 6" stroke-width="3"/>
    </g>
    <g fill="#c3d9bc" stroke="white" stroke-width="4">${roundabouts}</g>
    <path fill="#c2e3bf" d="M-2200 -1600H4060V220Q2160 303 1580 148C1350 113 1319 293 1105 228Q970 169 983 101L730 71Q362 -42 -2200 48Z"/>
    <path fill="#aad9f1" d="M1046 80C1066 27 1166 57 1245 1L1452 -33Q1225 106 1330 79Q1375 64 1412 71C1403 108 1267 132 1250 166Q1153 248 1100 184Z"/>
    <path fill="#b5dff3" d="M110 942q75-96 129-29l-71 42z"/>
    <path d="M1300 108Q1287 219 1384 403T1256 721Q1203 778 1250 915T1062 1341T1241 1766" fill="none" stroke="#a9d7ed" stroke-width="8"/>
    <g font-size="12" font-weight="600" fill="#87928f" text-anchor="middle" letter-spacing="1.3">${labels}</g>
    <g fill="#899598" font-size="10" letter-spacing="1.5" text-anchor="middle">
    <text x="884" y="414">MADHYA MARG</text><text x="543" y="825">DAKSHIN MARG</text><text transform="translate(623 660) rotate(-90)">JAN MARG</text><text transform="translate(1088 490) rotate(-90)">PURV MARG</text><text x="367" y="551">UDYOG PATH</text></g>
  </g>
  <g font-size="15" font-weight="600" text-anchor="middle">${places}</g>`;
}
canvas.innerHTML =
  '<svg id="scene" xmlns="http://www.w3.org/2000/svg" width="100%" height="100%"><g id="terrain">' +
  streets() +
  '</g><g id="overlay"></g></svg>';
const scene = document.querySelector('#scene'),
  terrain = document.querySelector('#terrain'),
  overlay = document.querySelector('#overlay');
let selection = {},
  zoom = 1,
  dx = 0,
  dy = 0,
  drag = null;

export function setMap(from, to, mode = 'planning', driverStop) {
  if (selection.from !== from || selection.to !== to || selection.driverStop !== driverStop)
    ((zoom = 1), (dx = dy = 0));
  selection = { from, to, mode, driverStop };
  draw();
}
export function adjustMap(action) {
  if (action === 'fit') {
    dx = dy = 0;
    zoom = 1;
  } else zoom = Math.max(0.6, Math.min(2.6, zoom * (action === 'zoom-in' ? 1.22 : 1 / 1.22)));
  draw();
}
function draw() {
  const { from, to, mode, driverStop } = selection;
  if (!from) return;
  const w = canvas.clientWidth,
    h = canvas.clientHeight;
  if (w < 60 || h < 60) return;
  const path = to ? route(from, to) : [[stops[from].x, stops[from].y]];
  const projected = path.map((p) => project(...p));
  if (stops[driverStop]) projected.push(project(stops[driverStop].x, stops[driverStop].y));
  const xs = projected.map((p) => p[0]),
    ys = projected.map((p) => p[1]);
  const left = Math.min(...xs),
    right = Math.max(...xs),
    top = Math.min(...ys),
    bottom = Math.max(...ys);
  const small = w < 520 || h < 400;
  const scale =
    Math.max(
      0.12,
      Math.min(
        small ? 0.76 : 1.24,
        (w - (small ? 108 : 220)) / (right - left || 1),
        (h - (small ? 146 : 265)) / (bottom - top || 1),
      ),
    ) * zoom;
  dx = Math.min(w * 0.7, Math.max(-w * 0.7, dx));
  dy = Math.min(h * 0.7, Math.max(-h * 0.7, dy));
  const tx = w / 2 - ((left + right) / 2) * scale + dx,
    ty = h / 2 - ((top + bottom) / 2) * scale + dy + (small ? -2 : 3);
  terrain.setAttribute('transform', `translate(${tx} ${ty}) scale(${scale})`);
  const point = (x, y) => {
    const [a, b] = project(x, y);
    return [a * scale + tx, b * scale + ty];
  };
  const line = path.map((p) => point(...p));
  const marker = (id, kind, label, below = false) => {
    const stop = stops[id],
      [x, y] = point(stop.x, stop.y);
    const width = Math.min(w - 68, (small ? 6.5 : 7.8) * label.length + 26);
    const rightPad = small && y > h - 180 ? 54 : 10;
    const centerX = Math.min(w - width / 2 - rightPad, Math.max(width / 2 + 8, x));
    const centerY = y + (below ? 34 : -34);
    const color = kind === 'end' ? '#152d31' : '#087957';
    return `<g filter="url(#shadow)"><g transform="translate(${centerX} ${centerY})">
    <rect x="${-width / 2}" y="-16" width="${width}" height="32" rx="9" fill="${color}"/>
    <text text-anchor="middle" y="4.5" fill="white" font-weight="600" font-size="${small ? 12 : 14}">${escape(label)}</text></g>
    <g transform="translate(${x} ${y})">${kind === 'end' ? '<rect x="-10" y="-10" width="20" height="20" rx="5" fill="#152d31" stroke="white" stroke-width="3"/><rect x="-3" y="-3" width="6" height="6" fill="white"/>' : '<circle r="18" fill="#00ad80" opacity=".16"/><circle r="10" fill="#087957" stroke="white" stroke-width="3"/><circle r="3.8" fill="white"/>'}</g></g>`;
  };
  let markup = '';
  if (mode === 'planning' || mode === 'offline')
    for (const s of Object.values(stops)) {
      if ([from, to].includes(s.id)) continue;
      const [x, y] = point(s.x, s.y);
      markup += `<g data-stop="${s.id}" class="stop" transform="translate(${x} ${y})"><title>${s.name}</title><circle r="14" fill="transparent"/><circle r="4.5" fill="#fff" stroke="#879d96" stroke-width="2"/></g>`;
    }
  if (to) {
    const d = 'M' + line.map((p) => p.join(' ')).join(' L');
    markup += `<g fill="none" stroke-linecap="round" stroke-linejoin="round">
    <path d="${d}" stroke="#fff" stroke-width="12"/><path d="${d}" stroke="#00543f" stroke-width="7.5"/><path d="${d}" stroke="#15946b" stroke-width="4"/></g>`;
    for (let i = 1; i < line.length; i++) {
      const [x, y] = line[i - 1],
        a = line[i][0] - x,
        b = line[i][1] - y;
      if (Math.hypot(a, b) > 90)
        markup += `<path d="m-3 -3 4 3-4 3" transform="translate(${x + a * 0.52} ${y + b * 0.52}) rotate(${(Math.atan2(b, a) * 180) / Math.PI})" stroke="#fff" stroke-width="1.8" fill="none"/>`;
    }
  }
  const reversed = line[0][1] > line.at(-1)[1];
  markup += marker(from, 'start', stops[from].name, reversed);
  if (to) markup += marker(to, 'end', stops[to].name, !reversed);
  if (stops[driverStop] && ![from, to].includes(driverStop))
    markup += marker(driverStop, 'driver', 'Driver · ' + stops[driverStop].name);
  overlay.innerHTML = markup;
}
scene.addEventListener('pointerdown', (e) => {
  if (e.target.closest('[data-stop]')) return;
  scene.setPointerCapture(e.pointerId);
  drag = [e.clientX - dx, e.clientY - dy];
});
scene.addEventListener('pointermove', (e) => {
  if (drag) {
    dx = e.clientX - drag[0];
    dy = e.clientY - drag[1];
    draw();
  }
});
scene.addEventListener('lostpointercapture', () => {
  drag = null;
});
new ResizeObserver(draw).observe(canvas);
