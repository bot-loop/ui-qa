// 기대값 뒤집기를 재는 시험 묶음이다. e2e/의 사본에 넣어 실행한다. docs/measurements/mutation.md 참고.
import { expect, test } from './fixtures';

test('연필을 담고 주문한다', { annotation: { type: 'tc', description: 'mut-order' } }, async ({ page }, testInfo) => {
  await page.goto('/');
  await page.getByRole('button', { name: '연필 담기' }).click();
  await expect(page.getByRole('status')).toHaveText('연필 담음');
  await page.getByRole('link', { name: '장바구니' }).click();
  await expect(page.getByRole('status')).toHaveText('합계 1200원');
  await page.getByRole('link', { name: '주문하기' }).click();
  await page.getByLabel('받는 사람').fill('시험 사용자');
  await page.getByRole('button', { name: '주문 제출' }).click();
  await expect(page.getByRole('status')).toHaveText('주문 완료: order-1');
  await testInfo.attach('screen:order-done', { body: await page.screenshot(), contentType: 'image/png' });
});

test('받는 사람 없이 주문하면 거부된다', { annotation: { type: 'tc', description: 'mut-reject' } }, async ({ page }) => {
  await page.goto('/checkout');
  await page.getByRole('button', { name: '주문 제출' }).click();
  await expect(page.getByRole('status')).toHaveText('주문 실패: 422');
});

test('연필과 공책을 담는다', { annotation: { type: 'tc', description: 'mut-cart' } }, async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: '연필 담기' }).click();
  await expect(page.getByRole('status')).toHaveText('연필 담음');
  await page.getByRole('button', { name: '공책 담기' }).click();
  await expect(page.getByRole('status')).toHaveText('공책 담음');
});
