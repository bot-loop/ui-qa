import { expect, test } from './fixtures';

test('데모 상점을 연다', { annotation: { type: 'tc', description: 'demo-open' } }, async ({ page }) => {
  await page.goto('/');
  await expect(page).toHaveTitle('데모 상점');
});
