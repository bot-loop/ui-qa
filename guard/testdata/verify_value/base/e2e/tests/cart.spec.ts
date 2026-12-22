import { expect, test } from './fixtures';

test('담는다', async ({ page }) => {
  await page.goto('/');
  const want = '100';
  await expect(page.getByTestId('total')).toHaveText(want);
});
