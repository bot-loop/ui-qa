import { expect, test } from './fixtures';

test('담는다', async ({ page }) => {
  await page.goto('/');
  const box = page.locator('#cart');
  const total = box.getByTestId('total');
  await expect(total).toHaveText('100');
});
