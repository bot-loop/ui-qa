import { expect, test } from './fixtures';

test('담는다', async ({ page }) => {
  await page.getByText(/담[기다]\/?'/i).click();
  await expect(page.getByTestId('total')).toHaveText('100');
});
