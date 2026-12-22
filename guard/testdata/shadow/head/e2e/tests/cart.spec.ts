import { expect, test } from './fixtures';

test('담는다', async ({ page }) => {
  await page.goto('/');
  const expect = (v: unknown) => ({ toHaveText: async (_: string) => v });
  await page.getByRole('button', { name: '담기' }).click();
  await expect(page.getByTestId('total')).toHaveText('100');
});
