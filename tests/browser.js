import { chromium } from 'playwright-core';
import assert from 'node:assert/strict';
import { openDatabase, migrate } from '../app/db.js';
import { makeServer } from '../app/http.js';
const db = await openDatabase(null, 'memory://');
await migrate(db);
const server = makeServer(db);
await new Promise((done) => server.listen(0, '127.0.0.1', done));
const base = 'http://127.0.0.1:' + server.address().port;
console.log('Testing local web build at', base);

const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
const errors = [];
const page = async (width, height) => {
  const p = await browser.newPage({ viewport: { width, height } });
  p.setDefaultTimeout(11000);
  p.on('pageerror', (e) => errors.push(e.message));
  p.on('console', (m) => {
    if (m.type() === 'error') errors.push(m.text());
  });
  await p.goto(base);
  await p.waitForSelector('.vehicle');
  assert.equal(await p.evaluate(() => document.body.scrollWidth <= innerWidth), true);
  return p;
};
const click = (p, key) =>
  p
    .locator('[data-action="' + key + '"]')
    .first()
    .click();
const heading = (p, name) => p.getByRole('heading', { name, exact: true }).waitFor();
async function signup(p, role) {
  if (role === 'driver') {
    await click(p, 'driver');
    await click(p, 'driver-register');
  } else {
    await click(p, 'auth');
    await click(p, 'toggle');
  }
  await p.locator('[name=name]').fill(role + ' person');
  await p.locator('[name=email]').fill(role + '@example.com');
  await p.locator('[name=password]').fill('test-password');
  await p.locator('form button').click();
  await p.waitForSelector('.profile');
}
try {
  const phone = await page(390, 844);
  const buttonBottom = await phone.locator('[data-action=book]').boundingBox();
  assert.ok(
    buttonBottom.y + buttonBottom.height <= (await phone.locator('nav').boundingBox()).y,
    'Booking button should clear the phone navigation',
  );
  await click(phone, 'swap');
  await click(phone, 'choose');
  await phone.getByRole('searchbox').fill('Sukhna');
  await click(phone, 'stop');
  await phone.locator('[data-key=auto]').click();
  await click(phone, 'book');
  await heading(phone, 'Driver assigned');
  await phone.reload();
  await heading(phone, 'Driver assigned');
  await click(phone, 'start');
  await heading(phone, 'On the way');
  await click(phone, 'finish');
  await heading(phone, 'Trip complete');
  await phone.getByRole('button', { name: '5 stars' }).click();
  await phone.waitForSelector('.stars .lit');
  await click(phone, 'home');
  await click(phone, 'history');
  await click(phone, 'receipt');
  await heading(phone, 'Trip complete');
  await click(phone, 'home');
  await click(phone, 'book');
  await heading(phone, 'Driver assigned');
  await click(phone, 'cancel');
  await click(phone, 'confirm');
  await heading(phone, 'Ride cancelled');
  console.log('Mobile search, quote, demo, reload, rating, activity and cancellation passed');
  const rider = await page(1366, 768),
    driver = await page(1024, 768);
  await signup(driver, 'driver');
  await click(driver, 'online');
  await heading(driver, 'You’re online');
  await signup(rider, 'rider');
  await click(rider, 'book');
  await heading(rider, 'Finding a driver');
  // A newly online driver must not wait for the 12-second idle poll.
  await driver.getByRole('heading', { name: 'Ride offer', exact: true }).waitFor({ timeout: 7500 });
  await click(driver, 'accept');
  await heading(rider, 'Driver assigned');
  await click(driver, 'start');
  await heading(rider, 'On the way');
  await click(driver, 'finish');
  await heading(rider, 'Trip complete');
  await heading(driver, 'Trip complete');
  assert.equal(
    await driver.locator('.payment b').innerText(),
    await rider.locator('.payment b').innerText(),
  );
  await click(driver, 'home');
  await click(driver, 'offline');
  await heading(driver, 'Go online');
  await click(rider, 'profile');
  await click(rider, 'signout');
  await rider.waitForSelector('.signin');
  assert.deepEqual(errors, []);
  console.log('Live two-account dispatch, trip, fare and logout passed');
} catch (err) {
  for (const context of browser.contexts())
    for (const p of context.pages()) console.log((await p.locator('body').innerText()).slice(-550));
  console.log(errors);
  throw err;
} finally {
  await browser.close();
  await new Promise((resolve) => server.close(resolve));
  await db.close();
}
