// 실패 원인 판정 실험(#63)의 시험 묶음이다. e2e/의 사본에 넣어 실행한다. 승인된 TC가 아니다.
import { expect, test } from './fixtures';

test('연필을 담고 장바구니를 본다', { annotation: { type: 'tc', description: 'fc-cart' } }, async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: '연필 담기' }).click();
  await expect(page.getByRole('status')).toHaveText('연필 담음');
  await page.goto('/cart');
  await expect(page.getByRole('status')).toHaveText('합계 1200원');
});

test('연필을 담아 주문한다', { annotation: { type: 'tc', description: 'fc-order' } }, async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: '연필 담기' }).click();
  await expect(page.getByRole('status')).toHaveText('연필 담음');
  await page.goto('/cart');
  await expect(page.getByRole('status')).toHaveText('합계 1200원');
  await page.goto('/checkout');
  await page.getByLabel('받는 사람').fill('시험 사용자');
  await page.getByRole('button', { name: '주문 제출' }).click();
  await expect(page.getByRole('status')).toHaveText('주문 완료: order-1');
});

test('연필과 공책을 잇달아 담는다', { annotation: { type: 'tc', description: 'fc-pair' } }, async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: '연필 담기' }).click();
  await page.getByRole('button', { name: '공책 담기' }).click();
  await page.waitForLoadState('networkidle');
  await page.goto('/cart');
  await expect(page.getByRole('status')).toHaveText('합계 4700원');
});
