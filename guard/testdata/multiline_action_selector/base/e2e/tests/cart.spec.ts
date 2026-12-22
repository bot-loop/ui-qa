import { expect, test } from './fixtures';

test('담는다', async ({ page }) => {
  await page
    .getByRole('button', { name: '담기' })
    .first()
    .click();
  await expect(page.getByTestId('total')).toHaveText('100');
});
