import { expect, test, type Page } from '@playwright/test';

const EMAIL = process.env.KFARM_EMAIL || 'admin@gmail.com';
const PASSWORD = process.env.KFARM_PASSWORD || 'password';

async function login(page: Page) {
  await page.goto('/');
  await expect(page.locator('#login-form')).toBeVisible();
  await page.locator('#login-form input[name=email]').fill(EMAIL);
  await page.locator('#login-form input[name=password]').fill(PASSWORD);
  await page.locator('#login-form button[type=submit]').click();
  await expect(page).toHaveURL(/#\/dashboard/);
  await expect(page.locator('#tb-title')).toHaveText('Обзор');
}

test('login reaches the dashboard without page errors', async ({ page }) => {
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));

  await login(page);

  // The regression this test guards against surfaced as "too much recursion"
  // and left the login screen visible with a broken auth state.
  await expect(page.locator('#auth-root')).toBeHidden();
  await expect(page.locator('#page')).toContainText('Агенты онлайн');
  expect(errors).toEqual([]);
});

test('the uptime chip is coherent for online and offline states', async ({ page }) => {
  await login(page);

  const label = page.locator('#tb-live-label');
  const uptime = page.locator('#tb-uptime');
  await expect(label).toHaveText(/^(ONLINE|OFFLINE)$/);

  const value = (await uptime.textContent())?.trim() || '';
  if ((await label.textContent())?.trim() === 'OFFLINE') {
    expect(value).toBe('0');
    await expect(page.locator('#tb-live')).toHaveClass(/off/);
  } else {
    expect(value).toMatch(/^(\d+д )?\d{2}:\d{2}:\d{2}$/);
    await expect(page.locator('#tb-live')).not.toHaveClass(/off/);
  }

  const agents = (await page.locator('#tb-agents').innerText()).replace(/\s+/g, ' ');
  expect(agents).toMatch(/агенты \d+\/\d+/);
});

test('core navigation renders every section', async ({ page }) => {
  await login(page);

  for (const [hash, title] of [
    ['#/servers', 'Серверы'],
    ['#/tasks', 'Задачи'],
    ['#/videos', 'База видео'],
    ['#/dashboard', 'Обзор'],
  ] as const) {
    await page.goto('/' + hash);
    await expect(page.locator('#tb-title')).toHaveText(title);
    await expect(page.locator('#page')).not.toBeEmpty();
  }
});

test('new task dialog opens and closes', async ({ page }) => {
  await login(page);

  await page.locator('#tb-newtask').click();
  await expect(page.locator('.modal')).toBeVisible();
  await expect(page.locator('.modal')).toContainText('Новая задача');
  await page.locator('.modal [data-action=modal-close]').first().click();
  await expect(page.locator('.modal')).toHaveCount(0);
});

test('a new user can register and lands on the dashboard', async ({ page }) => {
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));

  await page.goto('/');
  await expect(page.locator('#login-form')).toBeVisible();
  await page.locator('#auth-toggle').click();
  await expect(page.locator('#register-form')).toBeVisible();
  await expect(page.locator('#login-form')).toBeHidden();

  const stamp = Date.now();
  await page.locator('#register-form input[name=username]').fill('op' + stamp);
  await page.locator('#register-form input[name=email]').fill('op' + stamp + '@example.com');
  await page.locator('#register-form input[name=password]').fill('testpass123');
  await page.locator('#register-form input[name=password2]').fill('testpass123');
  await page.locator('#register-form button[type=submit]').click();

  await expect(page).toHaveURL(/#\/dashboard/);
  await expect(page.locator('#auth-root')).toBeHidden();
  await expect(page.locator('#page')).toContainText('Агенты онлайн');
  expect(errors).toEqual([]);
});

test('a finished video streams through an HTTP range request', async ({ page }) => {
  await login(page);

  // Use the live catalog so the test exercises the real presigned S3 link
  // instead of a fixture. Skip when the stack has no completed download yet.
  const probe = await page.evaluate(async () => {
    const token = localStorage.getItem('kfarm.access');
    const request = async (path: string) => {
      const response = await fetch(path, { headers: { Authorization: 'Bearer ' + token } });
      if (!response.ok) throw new Error(path + ' returned ' + response.status);
      return response.json();
    };
    const list = await request('/api/service/recommended?limit=1000');
    const done = (list.items || []).find((video: any) => video.metadata?.status === 'done');
    if (!done) return { skip: true as const };
    const info = await request('/api/service/video/' + done.id);
    if (!info.url) return { skip: true as const };
    const ranged = await fetch(info.url, { headers: { Range: 'bytes=0-1023' } });
    const bytes = await ranged.arrayBuffer();
    return {
      skip: false as const,
      status: ranged.status,
      length: bytes.byteLength,
      videoId: done.id,
    };
  });

  test.skip(probe.skip, 'no completed video download on this stack');
  if (probe.skip) return;
  expect(probe.status).toBe(206);
  expect(probe.length).toBe(1024);
});
