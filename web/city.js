// Curated meeting points on a schematic sector grid. Not a navigation map.
// Coordinates are approximate. Users share a meeting point, never a GPS trace.
const points = [
  ['plaza', 'Sector 17 Plaza', 'Fountain entrance', 4, 3, 30.74, 76.782],
  ['mall', 'Elante Mall', 'Gate 1, Industrial Area', 7, 6, 30.7056, 76.8013],
  ['lake', 'Sukhna Lake', 'Boating entrance', 7, 1, 30.7421, 76.8188],
  ['rock', 'Rock Garden', 'Main gate, Sector 1', 5, 1, 30.7538, 76.81],
  ['rose', 'Rose Garden', 'Sector 16', 3, 3, 30.7461, 76.7821],
  ['pu', 'Panjab University', 'Gate 1, Sector 14', 1, 3, 30.758, 76.7675],
  ['pgimer', 'PGIMER', 'Main entrance, Sector 12', 1, 2, 30.7652, 76.775],
  ['station', 'Railway Station', 'Chandigarh Junction', 9, 5, 30.7023, 76.8222],
  ['bus', 'ISBT Sector 43', 'Bus terminal', 2, 7, 30.7171, 76.7437],
  ['market', 'Sector 22 Market', 'Shastri Market', 3, 4, 30.734, 76.7731],
  ['isbt17', 'ISBT Sector 17', 'Local bus terminal', 4, 4, 30.7332, 76.7778],
  ['museum', 'Government Museum', 'Sector 10', 3, 2, 30.7515, 76.7878],
  ['club', 'Chandigarh Club', 'Sector 1', 4, 1, 30.7583, 76.7965],
  ['palate', 'Sector 8 Market', 'Madhya Marg', 5, 2, 30.7428, 76.7993],
  ['it', 'IT Park', 'DLF City Centre', 9, 2, 30.7268, 76.844],
  ['park', 'Japanese Garden', 'Sector 31', 6, 7, 30.7009, 76.7808],
  ['hospital', 'GMCH', 'Sector 32', 5, 7, 30.7085, 76.7797],
  ['leisure', 'Leisure Valley', 'Sector 10', 2, 2, 30.7559, 76.7832],
  ['lakeclub', 'Lake Club', 'Sector 6', 6, 2, 30.7421, 76.811],
  ['hills', 'Sector 26 Market', 'Grain market', 7, 3, 30.7278, 76.8151],
  ['centre', 'Sector 35 Market', 'Hotel lane', 3, 6, 30.72, 76.7634],
  ['sports', 'Cricket Stadium', 'Sector 16', 2, 4, 30.7416, 76.7728],
  ['airport', 'Chandigarh Airport', 'Departures', 7, 9, 30.6687, 76.7872],
  ['garden', 'Terraced Garden', 'Sector 33', 4, 6, 30.7166, 76.7714],
  ['tribune', 'Tribune Chowk', 'Industrial Area', 6, 6, 30.7069, 76.7913],
  ['pal', 'Palika Bazaar', 'Sector 19', 5, 4, 30.728, 76.7905],
  ['bird', 'Bird Park', 'Sector 1', 6, 1, 30.7524, 76.815],
  ['hockey', 'Hockey Stadium', 'Sector 42', 1, 6, 30.7232, 76.7431],
  ['mandi', 'Sector 34 Market', 'Exhibition ground', 4, 5, 30.722, 76.7728],
  ['war', 'War Memorial', 'Sector 3', 3, 1, 30.76, 76.79],
  ['schools', 'Sector 20 Market', 'Main market', 5, 5, 30.7198, 76.7823],
  ['centra', 'Centra Mall', 'Industrial Area', 7, 5, 30.7095, 76.8015],
];
export const stops = Object.fromEntries(
  points.map(([id, name, detail, x, y, lat, lng]) => [id, { id, name, detail, x, y, lat, lng }]),
);
export const vehicles = {
  standard: { name: 'City', seats: 4, base: 38, rate: 15, description: 'Everyday hatchback' },
  premium: { name: 'Premier', seats: 4, base: 65, rate: 21, description: 'Spacious sedan' },
  auto: { name: 'Auto', seats: 3, base: 25, rate: 11, description: 'Three-wheeler' },
};
export function distance(a, b) {
  const rad = Math.PI / 180;
  const x = (b.lng - a.lng) * Math.cos(((a.lat + b.lat) * rad) / 2);
  return 111.19 * Math.hypot(b.lat - a.lat, x);
}
export function estimate(from, to, vehicle) {
  const a = stops[from],
    b = stops[to],
    car = vehicles[vehicle];
  if (
    !Object.hasOwn(stops, from) ||
    !Object.hasOwn(stops, to) ||
    from === to ||
    !Object.hasOwn(vehicles, vehicle)
  )
    return null;
  const km = Math.max(0.5, Math.round(distance(a, b) * 12.5) / 10);
  const minutes = Math.ceil(km * (vehicle === 'auto' ? 3.4 : 2.7) + 2);
  return { from, to, vehicle, km, minutes, fare: Math.round(car.base + km * car.rate) };
}
// Alternate long and short legs along sector roads to keep the line close to the trip.
export function route(from, to) {
  const start = stops[from],
    end = stops[to];
  let { x, y } = start;
  const path = [[x, y]];
  const dx = end.x - x,
    dy = end.y - y;
  if (dx && dy) {
    if (Math.abs(dx) >= Math.abs(dy)) {
      x += Math.round(dx * 0.6);
      path.push([x, y], [x, end.y]);
    } else {
      y += Math.round(dy * 0.6);
      path.push([x, y], [end.x, y]);
    }
  }
  path.push([end.x, end.y]);
  return path.filter(([a, b], i) => !i || a !== path[i - 1][0] || b !== path[i - 1][1]);
}
