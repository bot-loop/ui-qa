# 화면 QA 주간 보고 2026-W50

- 기간: 2026-12-07부터 2026-12-14 전까지(UTC)
- 사람이 내려받은 실행만 셈

## 실행

| 항목 | 값 |
|---|---|
| 실행 수(approved) | 2 |
| seed 실행 | 1 |
| 결과를 남기지 못한 실행 | 1 |
| selection.json이 없는 폴더 | 1 |
| TC 실행 수 | 6 |
| 판정 pass | 2 |
| 판정 fail | 2 |
| 판정 undecidable | 1 |
| 판정 needs_check | 1 |
| flaky율(확정) | 16.7% (1/6) |
| 미확정 flaky 후보 | 1 |

## 단언 보호

| 항목 | 값 |
|---|---|
| 위반이 나온 실행 / 검사한 실행 | 33.3% (1/3) |
| 검사하지 않은 실행 | 1 |
| 위반 코드 <code>assertion&#95;changed</code> | 1 |
| 위반 코드 <code>disabled&#95;test</code> | 1 |

위반 수에는 사람이 `단언-승인`으로 승인한 변경도 들어감. 이 job은 승인 여부를 모름.

## 실패 원인 분포

- 실패 4건(seed 실행 제외)

| 원인 | 확정 | 미확정 후보 |
|---|---|---|
| product | 1 | 0 |
| automation | 0 | 0 |
| environment | 1 | 0 |
| flaky | 1 | 1 |
| unclassified | - | 0 |

### 확정한 실패

| run | tc | 원인 | note |
|---|---|---|---|
| 101-1 | demo-order | product | <code>주문 API가 500을 돌려줌</code> |
| 102-1 | demo-cart | flaky | <code>다시 실행에서 통과</code> |
| 103-1 | _run | environment | <code>러너가 도중에 멈춤</code> |

### 확정하지 않은 실패

| run | tc | 후보 |
|---|---|---|
| 102-1 | demo-order | flaky |

## 환경 버그

- 환경 탓으로 확정했거나 환경 규칙이 맞은 실패를 버그별로 묶음. 등록하지 않은 것은 같은 증상으로 묶음
- 버그도 증상도 몰라 묶지 못한 실패 0건

| 버그 | 상태 | 횟수(확정) | TC 수 | 처음 | 마지막 | 이슈 |
|---|---|---|---|---|---|---|
| <code>runner-stopped</code> | 고치지 않음 | 1 (1) | 1 | 2026-12-10 03:00 | 2026-12-10 03:00 | 없음 |
| <code>shop-start</code> | 고치지 않음 | 0 (0) | 0 | - | - | <https://github.com/example-org/shop/issues/3> |

## TC

- 보고를 만든 때의 `tc/` 기준

| 항목 | 값 |
|---|---|
| 에이전트 TC 비율(approved 가운데 agent) | 66.7% (2/3) |
| draft TC | 1 |
