import { expect, test } from './fixtures';

test('담는다', async ({ page }) => {
  await page.locator('#cart').waitFor();
  await expect(page.getByTestId('total')).toHaveText('100');
});
