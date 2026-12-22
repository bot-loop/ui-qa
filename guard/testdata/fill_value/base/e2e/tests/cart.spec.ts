import { expect, test } from './fixtures';

test('담는다', async ({ page }) => {
  await page.getByLabel('이름').fill('가');
  await expect(page.getByTestId('total')).toHaveText('100');
});
