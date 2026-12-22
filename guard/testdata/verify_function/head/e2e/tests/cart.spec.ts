import { expect, test } from './fixtures';

function total(page) {
  return page.getByTestId('subtotal');
}

test('담는다', async ({ page }) => {
  await page.goto('/');
  await expect(total(page)).toHaveText('100');
});
