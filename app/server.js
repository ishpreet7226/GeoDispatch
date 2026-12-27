import { openDatabase, migrate } from './db.js';
import { cleanSessions } from './auth.js';
import { makeServer } from './http.js';

const production = process.env.NODE_ENV === 'production' || !!process.env.RENDER;
const url = process.env.DATABASE_URL;
if (production && !url) throw new Error('DATABASE_URL is required in production.');
const db = await openDatabase(url, process.env.LOCAL_DATA);
try {
  await migrate(db);
} catch (err) {
  console.error(
    'Database startup failed. Check connectivity and migration history.',
    err.code ?? err.name,
  );
  await db.close();
  process.exit(1);
}
const server = makeServer(db, { secure: production });
const port = Number(process.env.PORT || 3100);
server.listen(port, production ? '0.0.0.0' : '127.0.0.1', () => {
  console.log('GeoDispatch listening at port', port, url ? '(PostgreSQL)' : '(embedded PostgreSQL)');
});
const clean = () => cleanSessions(db).catch((e) => console.error('Session cleanup failed', e.code));
const timer = setInterval(clean, 3600000);
clean();
function stop() {
  clearInterval(timer);
  // Let the driver drain its sockets before exiting. Keep a hard upper bound.
  const deadline = setTimeout(() => process.exit(1), 12000);
  server.close(async () => {
    await db.close();
    deadline.unref();
  });
}
process.once('SIGINT', stop);
process.once('SIGTERM', stop);
