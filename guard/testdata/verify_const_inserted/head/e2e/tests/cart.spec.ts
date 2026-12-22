import { expect, test } from './fixtures';

test('합계를 보여 준다', async ({ page }) => {
  await page.goto('/');
  const total = page
    .getByTestId('other')
    .getByTestId('total');
  await expect(total).toHaveText('100');
});
