import { expect, test } from './fixtures';

test('담는다', async ({ page }) => {
  await page.goto('/');
  await page.getByTestId('add').click();
  await expect(page.getByTestId('total')).toHaveText('100');
});
