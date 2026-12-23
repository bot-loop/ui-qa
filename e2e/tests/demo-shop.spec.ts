import { expect, test } from './fixtures';

test('상품 목록에 이름과 값, 담기 버튼이 보인다', { annotation: { type: 'tc', description: 'demo-items' } }, async ({ page }) => {
  await page.goto('/');
  await expect(page.getByRole('listitem')).toHaveText(['연필 1200원 연필 담기', '공책 3500원 공책 담기', '지우개 700원 지우개 담기']);
  await expect(page.getByRole('button')).toHaveText(['연필 담기', '공책 담기', '지우개 담기']);
});

test('담기 버튼을 누르면 장바구니에 한 개 담긴다', { annotation: { type: 'tc', description: 'demo-add' } }, async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: '연필 담기' }).click();
  await expect(page.getByRole('status')).toHaveText('연필 담음');
  await page.getByRole('link', { name: '장바구니' }).click();
  await expect(page.getByRole('listitem')).toHaveText(['연필 1개 1200원']);
});

test('같은 상품을 두 번 담으면 수량이 2개가 된다', { annotation: { type: 'tc', description: 'demo-add-twice' } }, async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: '연필 담기' }).click();
  await expect(page.getByRole('status')).toHaveText('연필 담음');
  // 두 번째에는 안내 문구가 그대로라 응답을 기다린 뒤 화면을 옮긴다.
  const added = page.waitForResponse('**/api/cart');
  await page.getByRole('button', { name: '연필 담기' }).click();
  await added;
  await page.getByRole('link', { name: '장바구니' }).click();
  await expect(page.getByRole('listitem')).toHaveText(['연필 2개 2400원']);
  await expect(page.getByRole('status')).toHaveText('합계 2400원');
});

test('장바구니에 담은 상품의 수량과 합계가 보인다', { annotation: { type: 'tc', description: 'demo-cart' } }, async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: '연필 담기' }).click();
  await expect(page.getByRole('status')).toHaveText('연필 담음');
  await page.getByRole('button', { name: '공책 담기' }).click();
  await expect(page.getByRole('status')).toHaveText('공책 담음');
  await page.getByRole('link', { name: '장바구니' }).click();
  await expect(page.getByRole('listitem')).toHaveText(['연필 1개 1200원', '공책 1개 3500원']);
  await expect(page.getByRole('status')).toHaveText('합계 4700원');
});

test('상품 하나를 담아 주문한다', { annotation: { type: 'tc', description: 'demo-order' } }, async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: '연필 담기' }).click();
  await expect(page.getByRole('status')).toHaveText('연필 담음');
  await page.getByRole('link', { name: '장바구니' }).click();
  await page.getByRole('link', { name: '주문하기' }).click();
  await page.getByLabel('받는 사람').fill('시험 사용자');
  await page.getByRole('button', { name: '주문 제출' }).click();
  await expect(page.getByRole('status')).toHaveText('주문 완료: order-1');
});
