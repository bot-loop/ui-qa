# TC

파일 하나가 TC 하나. 이름은 `<id>.yaml`. 이 폴더에는 `*.yaml`과 이 문서만 두고 하위 폴더와 링크는 오류. 계약은 `docs/design/v0.2.md` #9 절.

```yaml
version: 1
id: demo-order
title: 상품 하나를 담아 주문한다
audience: agent
status: draft
source: {doc: specs/demo-shop.md, section: 주문}
steps:
  - text: 상품 목록에서 연필을 담는다
    quote: 상품마다 담기 버튼이 있다
  - text: 받는 사람을 적고 주문을 제출한다
expect: e2e/expect/demo-order.yaml
gaps:
  - {kind: undefined, quote: 많이 주문하면 제한한다, question: 제한하는 수량이 몇 개인지}
```

| 필드 | 규칙 |
|---|---|
| `version` | 1 |
| `id` | 파일 이름과 같음. `^[a-z0-9][a-z0-9-]{1,62}$`. `demo-open`은 seed 테스트의 id라 쓰지 못함 |
| `title` | 한 줄, 1~200자, 제어 문자 없음 |
| `audience` | `human`(사용성, 시각 판단), `agent`(자동 실행) |
| `status` | `draft`, `approved` |
| `source.doc` | 저장소 기준 `.md` 경로. 저장소 안의 일반 파일 |
| `source.section` | 선택. 문서의 제목 줄에서 `#`과 공백을 뺀 글과 같음 |
| `steps` | 0~50개. `text`는 한 줄 1~300자. `quote`는 선택이고 근거가 되는 문서 문구 |
| `expect` | `agent`는 필수이고 `e2e/expect/<id>.yaml`. `human`은 적지 않음 |
| `gaps` | 선택. `kind`는 `undefined`, `conflict`. `question`은 필수, `quote`는 선택 |

## 검사

```sh
go run ./cmd/uiqa tc lint [--tc tc]
```

| 코드 | 수준 | 조건 |
|---|---|---|
| `invalid` | error | 필드 규칙 위반, YAML 오류(모르는 필드, 중복 키, 두 번째 문서), 저장소 밖이나 링크인 출처 문서 |
| `unexpected_file` | error | `tc/`의 다른 파일, 하위 폴더, 링크 |
| `reserved_id` | error | id가 `demo-open` |
| `source_missing`, `section_missing` | error | 문서나 제목이 없음 |
| `expect_missing` | error | `approved`인 `agent` TC의 기대값 파일이 없음 |
| `expect_invalid` | error | 기대값 파일의 형식 오류. `draft`도 확인 |
| `approved_gaps`, `approved_no_steps` | error | `approved`인데 `gaps`가 남거나 단계가 0개 |
| `gaps` | warning | `draft`에 `gaps`가 있음 |
| `quote_missing` | warning | `quote`가 문서에 없음. 공백을 하나로 줄여 비교 |

- 종료 코드: 0 통과(warning 포함), 1 error, 2 인자 오류, 3 폴더를 읽지 못함

## 실행

```sh
go run ./cmd/uiqa run --run <실행 id> [--tc tc] [--seed-when-empty]
```

- `audience: agent`이고 `status: approved`인 TC의 테스트만 실행. 테스트는 `tc` 주석의 값으로 TC와 이어짐
- 고른 테스트와 뺀 TC는 `out/<실행 id>/selection.json`에 남음
- 승인된 TC가 0개면 3. `--seed-when-empty`를 주면 seed 테스트 `demo-open`만 실행
- 종료 코드: 0 통과, 1 실패한 테스트, 2 인자 오류·검사 error·승인된 TC에 테스트가 없음, 3 목록 실패·선택과 목록이 다름·승인된 TC 0개·보고서 없음, 4 같은 실행 id의 파일이 있거나 쓰기 실패

## 승인

에이전트용 TC마다 `e2e/tests/`에 같은 id의 `tc` 주석을 단 테스트를 둠. 아직 테스트가 없는 `draft`는 `config_test.go`의 `casesWithoutTest`에 id를 적음. `approved`는 예외 없음

1. 초안은 `status: draft`로 올림
2. 사람이 출처 문서, 단계, 기대값을 확인하고 `status: approved`로 바꾸는 PR을 냄
3. `assertguard`가 `case_approved` 위반으로 표시. 작성자가 아닌 사람이 `단언-승인` 라벨을 닮
4. 승인된 TC의 수정과 삭제도 같은 절차
