import { readdir, readFile } from 'node:fs/promises';
import { createHash } from 'node:crypto';
import pg from 'pg';

export async function openDatabase(url, localPath = '.data') {
  if (!url) {
    const { PGlite } = await import('@electric-sql/pglite');
    const { pgcrypto } = await import('@electric-sql/pglite/contrib/pgcrypto');
    return new PGlite(localPath, { extensions: { pgcrypto } });
  }
  const pool = new pg.Pool({
    connectionString: url,
    max: 8,
    connectionTimeoutMillis: 5000,
    statement_timeout: 10000,
  });
  pool.on('error', (err) => console.error('Idle database connection failed', err.code));
  return {
    query: (...args) => pool.query(...args),
    close: () => pool.end(),
    async transaction(run) {
      const client = await pool.connect();
      try {
        await client.query('BEGIN');
        const result = await run({
          query: (...args) => client.query(...args),
          exec: (sql) => client.query(sql),
        });
        await client.query('COMMIT');
        return result;
      } catch (error) {
        await client.query('ROLLBACK');
        throw error;
      } finally {
        client.release();
      }
    },
  };
}

export async function migrate(db) {
  const folder = new URL('../migrations/', import.meta.url);
  const files = (await readdir(folder)).filter((name) => name.endsWith('.up.sql')).sort();
  await db.transaction(async (tx) => {
    await tx.query('SELECT pg_advisory_xact_lock(7017162)');
    await tx.exec(
      'CREATE TABLE IF NOT EXISTS dispatch_migrations (name text PRIMARY KEY, digest text NOT NULL, applied_at timestamptz DEFAULT now())',
    );
    for (const name of files) {
      const sql = (await readFile(new URL(name, folder), 'utf8')).replaceAll('\r\n', '\n');
      const digest = createHash('sha256').update(sql).digest('hex');
      const prev = await one(tx, 'SELECT digest FROM dispatch_migrations WHERE name=$1', [name]);
      if (prev) {
        if (prev.digest !== digest) throw new Error('Applied migration changed: ' + name);
        continue;
      }
      await tx.exec(sql);
      await tx.query('INSERT INTO dispatch_migrations (name,digest) VALUES ($1,$2)', [name, digest]);
    }
  });
}

export async function one(db, sql, args = []) {
  return (await db.query(sql, args)).rows[0];
}

export class Problem extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}
export function check(condition, status = 400, message = 'Check your request and try again.') {
  if (!condition) throw new Problem(status, message);
}
