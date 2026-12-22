import { expect, test } from './fixtures';

test('담는다', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: 'skip only fail' }).click();
  await expect(page.getByTestId('total')).toHaveText('100');
});
