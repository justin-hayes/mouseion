import { expect, test } from '../support/test';

type ManifestIcon = { src: string; sizes: string; type: string; purpose?: string };

test('the sign-in page links an installable manifest whose icons load', async ({ page }) => {
  await page.goto('/login');

  const links = await page.evaluate(() => {
    const href = (rel: string) => document.querySelector<HTMLLinkElement>(`link[rel="${rel}"]`)?.getAttribute('href') ?? null;
    return {
      manifest: href('manifest'),
      icon: href('icon'),
      appleTouchIcon: href('apple-touch-icon'),
    };
  });
  expect(links.manifest).toBe('/static/manifest.webmanifest');
  expect(links.icon).toBe('/static/icons/favicon.png');
  expect(links.appleTouchIcon).toBe('/static/icons/apple-touch-icon.png');

  const manifestResponse = await page.request.get(links.manifest!);
  expect(manifestResponse.status()).toBe(200);
  expect(manifestResponse.headers()['content-type']).toBe('application/manifest+json');
  const manifest = await manifestResponse.json();
  expect(manifest).toMatchObject({
    name: 'Mouseion',
    short_name: 'Mouseion',
    id: '/',
    start_url: '/',
    scope: '/',
    display: 'standalone',
    theme_color: '#F5F6F3',
    background_color: '#F5F6F3',
  });
  const manifestIcons = manifest.icons as ManifestIcon[];
  expect(manifestIcons.map(icon => icon.sizes).sort()).toEqual(['192x192', '512x512']);
  const purposeOf = (sizes: string) => manifestIcons.find(icon => icon.sizes === sizes)?.purpose?.split(/\s+/) ?? [];
  expect(purposeOf('512x512')).toEqual(expect.arrayContaining(['any', 'maskable']));
  expect(purposeOf('192x192')).toEqual(expect.arrayContaining(['any']));

  const icons = [
    ...manifestIcons.map(icon => ({ href: icon.src, sizes: icon.sizes })),
    { href: links.icon!, sizes: '32x32' },
    { href: links.appleTouchIcon!, sizes: '180x180' },
  ];
  for (const { href, sizes } of icons) {
    const response = await page.request.get(href);
    expect(response.status(), href).toBe(200);
    expect(response.headers()['content-type'], href).toContain('image/');
    const dimensions = await page.evaluate(src => new Promise<{ width: number; height: number }>((resolve, reject) => {
      const image = new Image();
      image.onload = () => resolve({ width: image.naturalWidth, height: image.naturalHeight });
      image.onerror = () => reject(new Error(`could not load icon ${src}`));
      image.src = src;
    }), href);
    expect(`${dimensions.width}x${dimensions.height}`, href).toBe(sizes);
  }
});
