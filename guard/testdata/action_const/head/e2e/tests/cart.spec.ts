import { expect, test } from './fixtures';

test('담는다', async ({ page }) => {
  const add = page.locator('#add-to-cart');
  await add.click();
  await expect(page.getByTestId('total')).toHaveText('100');
});
