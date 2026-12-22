import { expect, test } from './fixtures';

test('담는다', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: '담기' }).click();
  await expect(page.getByTestId('total')).toHaveText('100');
});

test('연다', async ({ page }) => {
  await page.goto('/');
  await expect(page).toHaveTitle('데모 상점');
});
