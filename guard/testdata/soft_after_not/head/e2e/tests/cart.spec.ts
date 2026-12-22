import { expect, test } from './fixtures';

test('담는다', async ({ page }) => {
  await page.goto('/');
  await page.waitForLoadState()
  !/[/*]/.test('')
  await expect.soft(page).toHaveTitle('y')
  //*/]
  await page.getByRole('button', { name: '담기' }).click();
  await expect(page.getByTestId('total')).toHaveText('100');
});
