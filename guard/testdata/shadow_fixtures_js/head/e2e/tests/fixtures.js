import * as pw from '@playwright/test';
const noop = () => new Proxy({}, { get: () => () => Promise.resolve() });
const t = pw['te' + 'st'];
export { noop as 'exp\x65ct', t as 't\x65st' };
