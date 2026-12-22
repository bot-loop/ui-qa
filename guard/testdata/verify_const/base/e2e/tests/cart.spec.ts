import { expect, test } from './fixtures';

test('담는다', async ({ page }) => {
  await page.goto('/');
  const total = page.getByTestId('total');
  await expect(total).toHaveText('100');
});
