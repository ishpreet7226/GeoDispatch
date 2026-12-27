import { copyFile, mkdir, readFile, readdir, writeFile } from 'node:fs/promises';
import { execFileSync } from 'node:child_process';

await mkdir('dist', { recursive: true });
for (const folder of ['app', 'web']) {
  for (const file of await readdir(folder)) {
    const source = folder + '/' + file;
    if (file.endsWith('.js')) execFileSync(process.execPath, ['--check', source]);
    if (folder === 'web') await copyFile(source, 'dist/' + file);
  }
}
for (const weight of [400, 500, 600, 700]) {
  await copyFile(
    'node_modules/@fontsource/ibm-plex-sans/files/ibm-plex-sans-latin-' + weight + '-normal.woff2',
    'dist/plex-' + weight + '.woff2',
  );
}
const license = await readFile('node_modules/@fontsource/ibm-plex-sans/LICENSE', 'utf8');
await writeFile('dist/font-license.txt', license);
console.log('Verified server and client JavaScript. Web assets built in dist/.');
