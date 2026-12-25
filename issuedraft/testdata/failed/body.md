## 상황

    결제 직전 화면에서 주문 버튼을 누르면 오류 화면이 나옴

## 실패

- TC: `demo-order` `장바구니에 담은 상품을 주문함`
- 출처 문서: `specs/demo-shop.md` `주문`
- 이유: `mismatch` (로그 2번 줄) `POST /api/orders: 상태 500, 기대 201`
- 이유: `screen_failed`
- 다시 실행한 판정: `fail`
- 원인 후보: `product` 「확정 전」

## 단계

1. `상품을 장바구니에 담음`
2. `주문을 제출함`

## 서버 로그

    {"time":"2026-12-23T01:00:01Z","test_id":"1234567890-1.demo-order.0","method":"POST","path":"/api/cart","status":201,"event":"cart.item_added"}
    {"time":"2026-12-23T01:00:02Z","test_id":"1234567890-1.demo-order.0","method":"POST","path":"/api/orders","status":500,"event":"server.error"}

## 재현 환경

- 커밋: `0123456789abcdef0123456789abcdef01234567`
- OS: `linux/amd64`
- Node: `v24.21.0`
- Playwright: `1.66.1`
- 실행 id: `1234567890-1`

## 재현 방법

    git checkout 0123456789abcdef0123456789abcdef01234567
    cd e2e
    npm ci --ignore-scripts
    npx playwright test tests/order.spec.ts

## 증거

- artifact: <https://github.com/example-org/shop/actions/runs/1234567890/artifacts/42>
- 폴더 `demo-order/`의 파일: `trace.zip`, `video.webm`, `server-log.jsonl`, `verdict.json`
- trace: artifact를 받아 푼 폴더에서 아래 명령

      npx playwright show-trace demo-order/trace.zip

## 담당 후보

- `example-org/qa`
