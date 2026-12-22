import { test as base, expect } from '@playwright/test';

export const test = base.extend({
  // 화면 이동, 페이지 안 fetch, request fixture의 요청에 x-test-id를 붙인다.
  extraHTTPHeaders: async ({}, use, testInfo) => {
    const ids = testInfo.annotations.filter((a) => a.type === 'tc').map((a) => a.description ?? '');
    const [tc] = ids;
    if (ids.length !== 1 || !/^[a-z0-9][a-z0-9-]{1,62}$/.test(tc)) {
      throw new Error(`tc 주석은 형식에 맞는 값 하나여야 함: ${JSON.stringify(ids)}`);
    }
    await use({ 'x-test-id': `${process.env.UIQA_RUN_ID}.${tc}.${testInfo.retry}` });
  },
});
export { expect };
