import { expect, test } from './fixtures';

test('담는다', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: '담기' }).click();
  // 합계를 본다

  await expect(page.getByTestId('total')).toHaveText('100'); /* 100원 */
});
