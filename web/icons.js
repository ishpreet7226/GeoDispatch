const paths = {
  car: 'M3 11l2-6h14l2 6M3 11h18a1 1 0 0 1 1 1v6H2v-6a1 1 0 0 1 1-1ZM5 18v2m14-2v2M6 14.5h2m8 0h2',
  wheel:
    'M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0ZM2 11Q12 7 22 11M4 12q7 1 7 10M20 12q-7 1-7 10M11 12h2',
  clock: 'M3 5v5h5M3 10a9 9 0 1 1 2 8m7-11v5l3 2',
  pin: 'M20 10c0 6-8 12-8 12S4 16 4 10a8 8 0 0 1 16 0ZM15 10a3 3 0 1 1-6 0 3 3 0 0 1 6 0',
  fit: 'M3 9V4h5m8 0h5v5m0 6v5h-5M8 20H3v-5M15 12a3 3 0 1 1-6 0 3 3 0 0 1 6 0',
  plus: 'M5 12h14M12 5v14',
  minus: 'M5 12h14',
  x: 'M6 6l12 12M18 6 6 18',
  arrow: 'M4 12h16m-6-6 6 6-6 6',
  back: 'M20 12H4m6-6-6 6 6 6',
  swap: 'M7 4v16m-4-4 4 4 4-4M17 20V4m-4 4 4-4 4 4',
  chevron: 'm9 6 6 6-6 6',
  down: 'm6 9 6 6 6-6',
  check: 'm4 12 5 5 11-11',
  locate:
    'M12 2v4m0 12v4M2 12h4m12 0h4M20 12a8 8 0 1 1-16 0 8 8 0 0 1 16 0ZM14 12a2 2 0 1 1-4 0 2 2 0 0 1 4 0',
  cash: 'M2 5h20v14H2ZM15 12a3 3 0 1 1-6 0 3 3 0 0 1 6 0M2 9q4 0 4-4m12 0q0 4 4 4M2 15q4 0 4 4m12 0q0-4 4-4',
  person: 'M16 7a4 4 0 1 1-8 0 4 4 0 0 1 8 0ZM4 21v-2a5 5 0 0 1 5-5h6a5 5 0 0 1 5 5v2',
  route: 'M6 14V6m0 0 3 3m-3-3L3 9m3 5a4 4 0 0 0 8 0v-4a4 4 0 0 1 8 0v7',
  search: 'M16 16l5 5m-3-11a8 8 0 1 1-16 0 8 8 0 0 1 16 0',
  info: 'M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0ZM12 11v5m0-9v.5',
  logout: 'M10 4H4v16h6m-1-8h12m-5-5 5 5-5 5',
  play: 'M7 4v16l13-8z',
  star: 'm12 2 3 6 7 1-5 5 1 7-6-3-6 3 1-7-5-5 7-1z',
};
export const icon = (name) =>
  '<svg aria-hidden="true" class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="' +
  paths[name] +
  '"/></svg>';
export const escape = (value) =>
  String(value ?? '').replace(/[&<>"']/g, (c) => '&#' + c.charCodeAt(0) + ';');
