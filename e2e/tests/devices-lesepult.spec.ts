import { expect, Page, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

// The Lesepult Devices & sync page (doc/design/redesign/designs/Devices.dc.html,
// DevicesMobile.dc.html and DeviceAdded.dc.html): cards, the documents
// worklist with link tabs, the one-time credentials dialog, the setup guides.
// The fixture server seeds three Unlinked documents and no Devices.
const compact = (projectName: string) => projectName.startsWith('compact');

async function addDevice(page: Page, name: string) {
  await page.goto('/devices');
  await page.locator('#connect-ereader').getByLabel('Device name').fill(name);
  await page.getByRole('button', { name: 'Add device' }).click();
  await expect(page.locator('#device-credential')).toBeVisible();
}

async function expectNoPageOverflow(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
}

test('the documents tabs are links that carry their state in the URL', async ({ page }) => {
  await signIn(page);
  await page.goto('/devices');

  const tabs = page.getByRole('navigation', { name: 'Document state' });
  await expect(tabs.getByRole('link')).toHaveText([/^Not linked\s*3$/, /^Several matches\s*0$/, /^Linked\s*1$/]);
  await expect(tabs.locator('[aria-current="page"]')).toHaveText(/^Not linked/);
  await expect(page.getByText('3 need your attention')).toBeVisible();
  await expect(page.locator('#unlinked-documents [data-unlinked-document]')).toHaveCount(3);

  await tabs.getByRole('link', { name: /^Several matches/ }).click();
  await expect(page).toHaveURL(/\/devices\?documents=several#documents$/);
  await expect(tabs.locator('[aria-current]')).toHaveText(/^Several matches/);
  await expect(page.getByText('No document matches several of your Books.')).toBeVisible();
  await expect(page.locator('[data-unlinked-document]')).toHaveCount(0);

  await tabs.getByRole('link', { name: /^Linked/ }).click();
  await expect(page).toHaveURL(/\/devices\?documents=linked#documents$/);
  await expect(page.locator('#confirmed-links [data-confirmed-link]')).toHaveCount(1);
  const toggle = page.locator('#confirmed-links .doc-row__toggle summary');
  if (await toggle.isVisible()) await toggle.click();
  await expect(page.locator('#confirmed-links').getByText(/^Unlink document/)).toBeVisible();
  await expect(page.getByText('Only links you confirmed are listed. Unlinking undoes the link.')).toBeVisible();

  await page.goto('/devices?documents=elsewhere');
  await expect(tabs.locator('[aria-current]')).toHaveText(/^Not linked/);
  await expectNoPageOverflow(page);
});

test('the tabs and the credential work without JavaScript', async ({ browser, baseURL }) => {
  const context = await browser.newContext({ baseURL, javaScriptEnabled: false });
  const page = await context.newPage();
  try {
    await signIn(page);
    await page.goto('/devices');
    const tabs = page.getByRole('navigation', { name: 'Document state' });
    await tabs.getByRole('link', { name: /^Linked/ }).click();
    await expect(tabs.locator('[aria-current]')).toHaveText(/^Linked/);

    await page.locator('#connect-ereader').getByLabel('Device name').fill('Plain');
    await page.getByRole('button', { name: 'Add device' }).click();
    // The dialog is inline content: visible, with its password as plain text
    // and no Copy button that would do nothing.
    const dialog = page.locator('dialog#device-credential');
    await expect(dialog).toBeVisible();
    await expect(dialog.getByText('This password will not be shown again.')).toBeVisible();
    await expect(page.locator('#device-password')).toBeVisible();
    await expect(dialog.getByRole('button', { name: /^Copy/ })).toHaveCount(0);
    await expect(dialog.getByRole('button', { name: 'Close' })).toHaveCount(0);
    await dialog.getByRole('link', { name: 'Done' }).click();
    await expect(page).toHaveURL(/\/devices$/);
    await expect(page.locator('dialog')).toHaveCount(0);
  } finally {
    await context.close();
  }
});

test('the credentials dialog is modal, copies each value, and removes the password when closed', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await signIn(page);
  await addDevice(page, "Justin's Palma 2");

  const dialog = page.getByRole('dialog', { name: "Justin's Palma 2 is ready" });
  await expect(dialog).toBeVisible();
  await expect(dialog.locator('h2')).toBeFocused();
  expect(await dialog.evaluate((node: HTMLDialogElement) => node.matches(':modal'))).toBe(true);
  await expect(dialog.locator('.credential-field__label')).toHaveText(['Mouseion address', 'Username', 'Password']);
  await expect(dialog.getByText('This password will not be shown again.')).toBeVisible();

  const password = (await page.locator('#device-password').textContent()) ?? '';
  const username = (await page.locator('#device-username').textContent()) ?? '';
  // The button's name changes to Copied, so find it by what it copies.
  const copyPassword = dialog.locator('button[data-copy="#device-password"]');
  await expect(copyPassword).toHaveAccessibleName('Copy Password');
  await copyPassword.click();
  await expect(copyPassword).toContainText('Copied');
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(password);
  await dialog.getByRole('button', { name: 'Copy Username' }).click();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(username);
  await dialog.getByRole('button', { name: 'Copy Mouseion address' }).click();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toMatch(/^http:\/\/[^/]+$/);

  await page.keyboard.press('Escape');
  await expect(page.locator('dialog')).toHaveCount(0);
  await expect(page.getByText(password)).toHaveCount(0);
  await expect(page.locator('#main-content')).toBeFocused();

  await addDevice(page, 'Second');
  await page.getByRole('button', { name: 'Close' }).click();
  await expect(page.locator('dialog')).toHaveCount(0);
});

test('a password stays selectable text and a reload never shows it again', async ({ page }) => {
  await signIn(page);
  await addDevice(page, 'Reload');
  const password = (await page.locator('#device-password').textContent()) ?? '';
  expect(await page.locator('#device-password').evaluate((node) => getComputedStyle(node).userSelect)).not.toBe('none');
  await page.goto('/devices');
  await expect(page.getByText(password)).toHaveCount(0);
  await expect(page.locator('dialog')).toHaveCount(0);
});

test('Revoke is a red text button behind its own confirmation, not a red fill', async ({ page }) => {
  await signIn(page);
  await addDevice(page, 'Revokable');
  await page.goto('/devices');
  const record = page.locator('article.device-card').filter({ hasText: 'Revokable' });
  const summary = record.getByText('Revoke access to Revokable');
  const danger = await page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--danger').trim());
  const channels = (value: string) => value.match(/\d+(\.\d+)?/g)?.slice(0, 3).map(Number).join(',');
  const rgb = await page.evaluate((hex) => {
    const probe = document.createElement('i');
    probe.style.color = hex;
    document.body.append(probe);
    const value = getComputedStyle(probe).color;
    probe.remove();
    return value;
  }, danger);
  expect(channels(await summary.evaluate((node) => getComputedStyle(node).color))).toBe(channels(rgb));

  await summary.click();
  const confirm = record.getByRole('button', { name: /^Revoke/ });
  await expect(confirm).toBeVisible();
  const style = await confirm.evaluate((node) => {
    const computed = getComputedStyle(node);
    return { background: computed.backgroundColor, color: computed.color };
  });
  expect(style.background === 'rgba(0, 0, 0, 0)' || style.background === 'transparent').toBe(true);
  expect(channels(style.color)).toBe(channels(rgb));
});

test('cards show the last sync in Europe/Berlin and UTC only under Technical details', async ({ page }) => {
  await signIn(page);
  await page.goto('/devices');
  // The fixture seeds Devices last seen at 18:30 UTC in January and July: Berlin
  // is one hour ahead of UTC in winter and two in summer.
  const cases = [
    { username: 'fixture-seen-winter', local: /^Jan 15,( 2026,)? 19:30$/, utc: '2026-01-15 18:30:00 UTC' },
    { username: 'fixture-seen-summer', local: /^Jul 15,( 2026,)? 20:30$/, utc: '2026-07-15 18:30:00 UTC' },
  ];
  for (const { username, local, utc } of cases) {
    const record = page.locator('article.device-card').filter({ hasText: username });
    await expect(record.locator('.device-card__last')).toHaveText(local);
    await expect(record.locator('.device-card__facts')).not.toContainText('UTC');
    const details = record.locator('.device-card__technical');
    await expect(details.locator('dd').first()).toBeHidden();
    await details.locator('summary').click();
    await expect(details.locator('dd').first()).toHaveText(utc);
  }
  await expect(page.locator('article.device-card').filter({ hasText: 'fixture-seen-winter' }).locator('time')).toHaveCount(0);
});

test('the setup guides are four numbered cards that keep their anchors', async ({ page }) => {
  await signIn(page);
  await page.goto('/devices');
  const setup = page.locator('#setup');
  await expect(setup.getByRole('heading', { level: 2, name: 'Set up' })).toBeVisible();
  await expect(setup.getByRole('heading', { level: 3 })).toHaveText([
    'KOReader plugin',
    'Reading feed (OPDS)',
    'Calibre plugin',
    'Preparing EPUBs',
  ]);
  for (const id of ['koreader-plugin', 'reading-feed', 'calibre-plugin', 'preparing-epubs']) {
    await expect(page.locator(`#${id}`)).toBeVisible();
    await expect(page.locator(`#${id} ol.setup-steps > li`).first()).toBeVisible();
  }
  // Each step carries its number as a counter, drawn in a circle.
  const steps = page.locator('#calibre-plugin ol.setup-steps > li');
  await expect(steps).toHaveCount(3);
  for (const step of await steps.all()) {
    const marker = await step.evaluate((item) => {
      const before = getComputedStyle(item, '::before');
      return { content: before.content, width: before.width, radius: before.borderTopLeftRadius };
    });
    expect(marker.content).toBe('counter(setup-step)');
    expect(marker.width).toBe('26px');
    expect(parseFloat(marker.radius)).toBeGreaterThan(10);
  }
  await expect(page.locator('#reading-feed-address')).toHaveValue(/^http:\/\/.+\/opds$/);

  // The guide's three decision bullets are prose-list items, not numbered steps.
  const guideSteps = page.locator('#preparing-epubs ol.setup-steps > li');
  await expect(guideSteps).toHaveCount(7);
  const decisionItems = page.locator('#preparing-epubs ol.setup-steps ul > li');
  await expect(decisionItems).toHaveCount(3);
  for (const item of await decisionItems.all()) {
    expect(await item.evaluate((el) => getComputedStyle(el, '::before').content)).toBe('none');
  }

  await page.goto('/devices#calibre-plugin');
  await expect(page.locator('#calibre-plugin')).toBeInViewport();
  await page.locator('#calibre-plugin a[href="#preparing-epubs"]').click();
  await expect(page.locator('#preparing-epubs')).toBeInViewport();
});

test('the Reading feed address copies with its button', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await signIn(page);
  await page.goto('/devices');
  const copy = page.locator('#reading-feed button[data-copy="#reading-feed-address"]');
  await expect(copy).toHaveAccessibleName('Copy feed address');
  await copy.click();
  await expect(copy).toContainText('Copied');
  expect(await page.evaluate(() => navigator.clipboard.readText())).toMatch(/^http:\/\/.+\/opds$/);
});

test('document rows show their actions inline, or expand on tap in the compact layout', async ({ page }) => {
  await signIn(page);
  await page.goto('/devices');
  const row = page.locator('#unlinked-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa');
  const picker = row.getByLabel(/^Book to link/);
  const toggle = row.locator('.doc-row__toggle summary');
  if (compact(test.info().project.name)) {
    await expect(picker).toBeHidden();
    await expect(toggle).toBeVisible();
    expect((await toggle.boundingBox())?.height).toBeGreaterThanOrEqual(44);
    await toggle.click();
    await expect(picker).toBeVisible();
    await toggle.click();
    await expect(picker).toBeHidden();
    // A tap on the row's text, not only its chevron, expands it.
    await row.locator('.doc-row__title').click();
    await expect(picker).toBeVisible();
    for (const control of await row.locator('select, button[type="submit"], summary').all()) {
      if (await control.isVisible()) expect((await control.boundingBox())?.height).toBeGreaterThanOrEqual(44);
    }
    await expectNoPageOverflow(page);
  } else {
    await expect(toggle).toBeHidden();
    await expect(picker).toBeVisible();
  }
});

test('the compact document rows expand without JavaScript', async ({ browser, baseURL }) => {
  test.skip(!compact(test.info().project.name), 'The compact layout only');
  const context = await browser.newContext({ baseURL, javaScriptEnabled: false, viewport: { width: 375, height: 667 } });
  const page = await context.newPage();
  try {
    await signIn(page);
    await page.goto('/devices');
    const row = page.locator('#unlinked-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa');
    await expect(row.getByLabel(/^Book to link/)).toBeHidden();
    await row.locator('.doc-row__toggle summary').click();
    await expect(row.getByLabel(/^Book to link/)).toBeVisible();
  } finally {
    await context.close();
  }
});

test('Devices text keeps its contrast in the light and dark themes', async ({ page }) => {
  await signIn(page);
  await addDevice(page, 'Contrast');
  await page.getByRole('link', { name: 'Done' }).click();
  await page.goto('/devices');
  const samples = [
    page.locator('.device-card__title span').first(),
    page.locator('.device-card__facts dt').first(),
    page.locator('.device-card__last').first(),
    page.locator('.device-card__technical summary').first(),
    page.locator('.confirmation summary').first(),
    page.locator('.documents__attention'),
    page.locator('.documents-tab--current'),
    page.locator('.documents-tab__count--attention').first(),
    page.locator('.doc-row__meta').first(),
    page.locator('.doc-row__title').first(),
    page.locator('.setup-card__head span').first(),
    page.locator('.setup-card__download').first(),
    page.locator('.devices__action--primary'),
    page.locator('.copy-button').first(),
  ];
  for (const sample of samples) {
    if (!(await sample.isVisible())) continue;
    const ratio = await sample.evaluate(renderedTextContrast);
    expect(ratio, await sample.evaluate((node) => node.className)).toBeGreaterThanOrEqual(4.5);
  }
  // The dialog, its warning and its Copy buttons too.
  await addDevice(page, 'Dialog');
  for (const selector of ['.credential-dialog__warning', '.credential-dialog__title p', '.credential-field__label', '.credential-field code', '.copy-button', '.credential-dialog__done']) {
    const sample = page.locator(`dialog ${selector}`).first();
    expect(await sample.evaluate(renderedTextContrast), selector).toBeGreaterThanOrEqual(4.5);
  }
  await expectNoPageOverflow(page);
});

test('the page fits narrow screens and a doubled text size', async ({ page }) => {
  await signIn(page);
  await page.goto('/devices');
  await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
  await expectNoPageOverflow(page);
});
