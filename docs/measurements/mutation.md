# 기대값 뒤집기 측정

`mutate/testdata/demo/`의 시험 묶음으로 잰 결과. 승인된 TC의 결과가 아님

## 측정 조건

- 날짜: 2026-12-23
- 커밋: `6379a6e`(main)
- 버전: macOS 27.0.1 arm64, Go 1.27.4, Node 24.21.0, Playwright 1.66.1
- 명령: [v0.2 계약](../design/v0.2.md) #12 절 「데모 전체 실행과 문서」의 명령 그대로
- 기대값: `mutate/testdata/demo/expect/`. TC 셋 모두 `ordered: true`
- 기준 화면: 같은 컴퓨터의 앞 실행(`m1`)에서 만든 `order-done.png`, 허용 비율 0.01

## 결과의 뜻

- 살아남은 것 1개: `mut-order`의 주문 완료 화면을 빈 화면으로 바꿔도 `needs_check`. 허용 비율 0.01 안의 차이라 실패로 잡히지 않음
- 재지 않은 TC 없음
- 승인된 TC는 0개라 #14 뒤에 다시 재야 함
- 아래는 `uiqa mutate --doc`이 만든 내용

## 기대값 뒤집기 m2

- 뒤집은 것 28개: 잡음 27, 살아남음 1, 판정 불가 0

| TC | 뒤집은 것 | 잡음 | 살아남음 | 판정 불가 |
|---|---|---|---|---|
| mut-cart | 8 | 8 | 0 | 0 |
| mut-order | 16 | 15 | 1 | 0 |
| mut-reject | 4 | 4 | 0 | 0 |

### 살아남은 것

| TC | 뒤집기 | 대상 | 원래 | 뒤집은 값 | 판정 | 이유 |
|---|---|---|---|---|---|---|
| mut-order | screen_blank | screens[order-done] | 기준 화면 | 단색 #ffffff 화면 | needs_check | screen_diff_small |

### 순서를 보지 않는 TC

- 없음

### 재지 않은 TC

- 없음
