import { test, expect, type Page } from '@playwright/test';
// These acceptance tests use the real disposable Gather backend (BASE_URL), never API route mocks.
async function createProfile(page: Page, name: string) {
  const input = page.getByRole('textbox', { name: 'New profile name', exact: true });
  await expect(
    input.or(page.getByRole('textbox', { name: 'Source URL', exact: true }))
  ).toBeVisible();
  if (!(await input.isVisible()))
    await page.getByRole('button', { name: 'Switch profile', exact: true }).click();
  await input.fill(name);
  await page.getByRole('button', { name: 'Create profile', exact: true }).click();
}

test('profile survives reload, mobile destinations have accessible icon-only links', async ({
  page,
  isMobile
}, testInfo) => {
  await page.goto('/?url=https%3A%2F%2Fexample.org%2Fvideo');
  const name = `Browser ${testInfo.project.name} ${Date.now()}`;
  await createProfile(page, name);
  await expect(page.getByRole('textbox', { name: 'Source URL', exact: true })).toHaveValue(
    'https://example.org/video'
  );
  await page.reload();
  await expect(page.getByRole('heading', { name: 'Gather something good' })).toBeVisible();
  if (isMobile) {
    const nav = page.getByRole('navigation', { name: 'Mobile navigation', exact: true });
    await expect(nav.getByRole('link', { name: 'Download', exact: true })).toBeVisible();
    await expect(nav.getByRole('link', { name: 'Library', exact: true })).toBeVisible();
    for (const label of await nav.locator('.ts-nav-label,.ts-menu-trigger>span').all()) {
      const box = await label.boundingBox();
      expect(box?.width).toBeLessThanOrEqual(1);
      expect(box?.height).toBeLessThanOrEqual(1);
    }
    await nav.getByRole('button', { name: 'Menu', exact: true }).click();
    const drawer = page.getByRole('dialog');
    await drawer.getByRole('link', { name: 'Recipes', exact: true }).click();
  } else
    await page
      .getByRole('navigation', { name: 'Main navigation', exact: true })
      .getByRole('link', { name: 'Recipes', exact: true })
      .click();
  await expect(page.getByRole('heading', { name: 'Recipes', exact: true, level: 1 })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Music', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'New recipe', exact: true }).click();
  await page.getByRole('textbox', { name: 'Name', exact: true }).fill('Browser recipe');
  await page.getByRole('button', { name: 'Preview cleanup and path', exact: true }).click();
  const preview = page.getByRole('region', { name: 'Recipe preview', exact: true });
  await expect(preview.locator('dl').getByText('Song', { exact: true })).toBeVisible();
  await expect(preview.locator('dl').getByText('Artist/Song.mp3', { exact: true })).toBeVisible();
  const promotional = preview.getByRole('checkbox', {
    name: 'Apply suggestion: Remove promotional suffix',
    exact: true
  });
  await expect(promotional).toBeChecked();
  await promotional.uncheck();
  await expect(
    preview.locator('dl').getByText('Song [Official Video]', { exact: true })
  ).toBeVisible();
  await promotional.check();
  await expect(preview.locator('dl').getByText('Song', { exact: true })).toBeVisible();
  await expect(preview.locator('pre')).toHaveCount(0);
  await page.getByRole('button', { name: 'Save recipe', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Browser recipe', exact: true })).toBeVisible();
  const recipeCard = page
    .locator('article')
    .filter({ has: page.getByRole('heading', { name: 'Browser recipe', exact: true }) });
  await recipeCard.getByRole('button', { name: 'Edit', exact: true }).click();
  await expect(
    page.getByRole('checkbox', { name: 'Remove promotional suffix', exact: true })
  ).toBeChecked();
  await page.getByRole('textbox', { name: 'Name', exact: true }).fill('Edited recipe');
  await page.getByRole('button', { name: 'Save recipe', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Edited recipe', exact: true })).toBeVisible();
  await page.goto('/settings');
  const channel = page.getByRole('combobox', { name: 'Update channel', exact: true });
  await channel.selectOption('stable');
  await page.waitForResponse((response) => new URL(response.url()).pathname === '/api/state');
  await expect(channel).toHaveValue('stable');
  await page.goto('/recipes');
  await page.getByRole('button', { name: 'Switch to German', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Rezepte', exact: true, level: 1 })).toBeVisible();
  await page.getByRole('button', { name: 'Farbschema wechseln', exact: true }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
});

test('playlist decisions, completion notifications and subscriptions remain personal', async ({
  page
}, testInfo) => {
  test.setTimeout(90000);
  const identity = `browser-${testInfo.project.name}-${Date.now()}`;
  await page.goto('/');
  await createProfile(page, identity);
  await page
    .getByRole('textbox', { name: 'Source URL', exact: true })
    .fill(`https://www.youtube.com/watch?v=${identity}&list=fixture`);
  await page
    .getByRole('combobox', { name: 'Recipe', exact: true })
    .selectOption({ label: 'Music' });
  const musicRecipe = await page
    .getByRole('combobox', { name: 'Recipe', exact: true })
    .inputValue();
  await page.getByRole('button', { name: 'Preview items', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Playlist review', exact: true })).toBeVisible();
  const first = page.getByRole('checkbox', { name: `Fixture ${identity}`, exact: true });
  const second = page.getByRole('checkbox', { name: 'Second fixture', exact: true });
  await expect(first).toBeChecked();
  await expect(second).toBeChecked();
  await second.uncheck();
  await page.getByRole('button', { name: 'Download selected', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Jobs', exact: true, level: 1 })).toBeVisible();
  const jobState = page.locator('article .tag');
  await expect(jobState).toHaveText(/^(completed|failed|cancelled|skipped)$/, { timeout: 60000 });
  await expect(jobState).toHaveText('completed');
  await expect(page.getByRole('heading', { name: 'Second fixture', exact: true })).toHaveCount(0);
  await page.goto('/notifications');
  await expect(
    page.getByRole('heading', { name: 'Notifications', exact: true, level: 1 })
  ).toBeVisible();
  await expect(page.locator('article.unread')).not.toHaveCount(0);
  await page.getByRole('checkbox', { name: 'info', exact: true }).uncheck();
  await expect(page.getByRole('heading', { name: '0 unread', exact: true })).toBeVisible();
  await page.getByRole('checkbox', { name: 'info', exact: true }).check();
  await expect(page.locator('article.unread')).not.toHaveCount(0);
  await page.getByRole('button', { name: 'Mark all read', exact: true }).click();
  await expect(page.getByRole('heading', { name: '0 unread', exact: true })).toBeVisible();
  await page.goto('/subscriptions');
  await page.getByRole('button', { name: 'New subscription', exact: true }).click();
  await page.getByRole('textbox', { name: 'Name', exact: true }).fill('Personal source');
  await page
    .getByRole('textbox', { name: 'Source URL', exact: true })
    .fill(`https://www.youtube.com/@${identity}-subscription`);
  await expect(
    page.getByRole('combobox', { name: 'Initial existing items', exact: true })
  ).toHaveValue('future');
  await expect(page.getByRole('combobox', { name: 'New items', exact: true })).toHaveValue(
    'review'
  );
  await page.getByRole('button', { name: 'Save subscription', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Personal source', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'New subscription', exact: true }).click();
  await page.getByRole('textbox', { name: 'Name', exact: true }).fill('Personal ARD season');
  await page
    .getByRole('textbox', { name: 'Source URL', exact: true })
    .fill('https://www.ardmediathek.de/serie/example/staffel-11/collection/11');
  await expect(page.getByText('Videos (season)', { exact: true })).toBeVisible();
  await expect(page.getByRole('combobox', { name: 'Content', exact: true })).toHaveCount(0);
  await page.getByRole('button', { name: 'Save subscription', exact: true }).click();
  await expect(
    page.getByRole('heading', { name: 'Personal ARD season', exact: true })
  ).toBeVisible();

  await page.getByRole('button', { name: 'Switch profile', exact: true }).click();
  await page
    .getByRole('textbox', { name: 'New profile name', exact: true })
    .fill(`${identity}-other`);
  await page.getByRole('button', { name: 'Create profile', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Personal source', exact: true })).toHaveCount(0);
  await expect(page.getByText('No subscriptions yet.', { exact: true })).toBeVisible();
  await page.goto('/library');
  const sharedFile = page
    .locator('article')
    .filter({ has: page.getByRole('heading', { name: `Fixture ${identity}`, exact: true }) });
  await sharedFile.getByRole('button', { name: 'Redownload…', exact: true }).click();
  await expect(page.getByRole('alert')).toContainText(
    'This shared file cannot be replaced from this profile.'
  );
  await page.goto('/notifications');
  await expect(page.getByText('No notifications at these levels.', { exact: true })).toBeVisible();
  await expect(page.getByRole('checkbox', { name: 'info', exact: true })).toBeChecked();
  await page.getByRole('checkbox', { name: 'info', exact: true }).uncheck();
  await page.reload();
  await expect(page.getByRole('checkbox', { name: 'info', exact: true })).not.toBeChecked();
  await page.getByRole('button', { name: 'Switch profile', exact: true }).click();
  await page.getByRole('button', { name: identity, exact: true }).click();
  await expect(page.getByRole('checkbox', { name: 'info', exact: true })).toBeChecked();
  await page.reload();
  await expect(page.getByRole('checkbox', { name: 'info', exact: true })).toBeChecked();
  await page.goto('/subscriptions');
  await expect(page.getByRole('heading', { name: 'Personal source', exact: true })).toBeVisible();
  await page.goto('/recipes');
  const videoRecipe = page
    .locator('article')
    .filter({ has: page.getByRole('heading', { name: 'Video', exact: true }) });
  await expect(
    videoRecipe.getByRole('button', { name: 'Default recipe', exact: true })
  ).toBeVisible();
  await page.goto('/library');
  const ownedFile = page
    .locator('article')
    .filter({ has: page.getByRole('heading', { name: `Fixture ${identity}`, exact: true }) });
  const replacement = page.waitForRequest(
    (request) =>
      request.method() === 'POST' &&
      /\/api\/files\/[^/]+\/redownload$/.test(new URL(request.url()).pathname)
  );
  page.once('dialog', (dialog) => dialog.accept());
  await ownedFile.getByRole('button', { name: 'Redownload…', exact: true }).click();
  expect((await replacement).postDataJSON()).toEqual({ recipe_id: musicRecipe });
  await page.goto('/jobs');
  await expect(page.getByText('completed', { exact: true })).toHaveCount(2, { timeout: 60000 });
});

for (const mode of ['archive', 'browser']) {
  for (const initial of ['Video', 'Music']) {
    for (const final of ['Video', 'Music']) {
      test(`single preview ${initial} to ${final} via ${mode}`, async ({ page }, info) => {
        test.setTimeout(90000);
        const identity = `single-${info.project.name}-${Date.now()}`;
        const url = `https://www.youtube.com/watch?v=${identity}`;
        await page.goto('/');
        await createProfile(page, identity);
        await page.getByRole('textbox', { name: 'Source URL', exact: true }).fill(url);
        const recipe = page.getByRole('combobox', { name: 'Recipe', exact: true });
        await recipe.selectOption({ label: initial });
        const original = await recipe.inputValue();
        await page
          .getByRole('checkbox', { name: 'Download to this device' })
          .setChecked(mode === 'browser');
        await page.getByRole('button', { name: 'Preview items' }).click();
        const item = page.getByRole('combobox', { name: `Recipe for Fixture ${identity}` });
        await expect(item).toHaveValue(original);
        if (initial !== final) await item.selectOption({ label: final });
        const selected = await item.inputValue();
        await expect(recipe).toHaveValue(original);
        const response = page.waitForResponse('**/api/jobs');
        const download = mode === 'browser' ? page.waitForEvent('download') : undefined;
        await page.getByRole('button', { name: 'Download selected' }).click();
        const submitted = await response;
        expect(submitted.request().postDataJSON()).toEqual({
          urls: [url],
          recipe_id: selected,
          mode,
          keep: false
        });
        expect(submitted.ok()).toBeTruthy();
        const { jobs } = await submitted.json();
        expect(jobs).toHaveLength(1);
        if (download) {
          const file = await download;
          expect(await file.failure()).toBeNull();
          expect(file.suggestedFilename()).toMatch(final === 'Music' ? /\.mp3$/ : /\.mkv$/);
        }
        await expect(page.locator('article .tag')).toHaveText('completed', { timeout: 60000 });
      });
    }
  }
}

for (const device of [false, true]) {
  test(`direct download without preview, device=${device}`, async ({ page }, info) => {
    test.setTimeout(90000);
    const identity = `direct-${info.project.name}-${Date.now()}`;
    const url = `https://www.youtube.com/watch?v=${identity}`;
    await page.goto('/');
    await createProfile(page, identity);
    await page.getByRole('textbox', { name: 'Source URL' }).fill(url);
    const recipe = page.getByRole('combobox', { name: 'Recipe', exact: true });
    await recipe.selectOption({ label: 'Video' });
    const id = await recipe.inputValue();
    const target = page.getByRole('checkbox', { name: 'Download to this device' });
    await expect(target).not.toBeChecked();
    await target.check();
    const retain = page.getByRole('checkbox', { name: 'Also keep in library' });
    await retain.check();
    const [left, right] = await Promise.all([target.boundingBox(), retain.boundingBox()]);
    expect(right!.x).toBeGreaterThan(left!.x + left!.width);
    expect(Math.abs(right!.y - left!.y)).toBeLessThan(2);
    if (!device) await target.uncheck();
    const requests: string[] = [];
    page.on('request', (request) => {
      if (request.method() === 'POST') requests.push(new URL(request.url()).pathname);
    });
    const response = page.waitForResponse('**/api/jobs');
    const download = device ? page.waitForEvent('download') : undefined;
    await page.getByRole('button', { name: 'Direct download' }).click();
    const submitted = await response;
    expect(requests).toEqual(['/api/jobs']);
    expect(submitted.request().postDataJSON()).toEqual({
      urls: [url],
      recipe_id: id,
      mode: device ? 'browser' : 'archive',
      keep: device
    });
    expect(submitted.status()).toBe(202);
    if (download) expect(await (await download).failure()).toBeNull();
    await expect(page.locator('article .tag')).toHaveText('completed', { timeout: 60000 });
  });
}

test('failed browser download stays in Jobs without requesting an attachment', async ({
  page,
  context
}, info) => {
  const identity = `fail-download-${info.project.name}-${Date.now()}`;
  await page.goto('/');
  await createProfile(page, identity);
  await page
    .getByRole('textbox', { name: 'Source URL' })
    .fill(`https://www.youtube.com/watch?v=${identity}`);
  await page.getByRole('checkbox', { name: 'Download to this device' }).check();
  const files: string[] = [];
  context.on('request', (request) => {
    if (/^\/api\/jobs\/[^/]+\/file$/.test(new URL(request.url()).pathname))
      files.push(request.url());
  });
  const tabs: Page[] = [];
  context.on('page', (tab) => tabs.push(tab));
  await page.getByRole('button', { name: 'Direct download' }).click();
  await expect(page.locator('article .tag')).toHaveText('failed', { timeout: 20000 });
  await expect(page.getByRole('button', { name: 'Retry', exact: true })).toBeVisible();
  await expect(page.locator('article .error-text')).toContainText('Wait before retrying');
  await expect(page.locator('article')).toContainText('Stage: download');
  await expect(page.locator('article code')).toHaveText(/^[0-9a-f]{32}$/);
  await expect(page.locator('body')).not.toContainText('fixture-secret');
  await page.getByRole('button', { name: 'Switch to German' }).click();
  await expect(page.locator('article .error-text')).toContainText('Warte vor dem nächsten Versuch');
  expect(files).toHaveLength(0);
  expect(tabs).toHaveLength(0);
});
