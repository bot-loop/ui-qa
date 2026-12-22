# ui-qa

고객 화면의 기능을 Playwright로 E2E 확인하는 저장소다.

- 에이전트가 테스트를 만들고 고쳐도 단언(`expect`)과 기대값은 사람만 바꾼다
- 통과·실패는 서버 로그로 판정한다
- 가상 고객 실험은 별도 폴더(`experiments/virtual-users/`)에서 한다

`bot-record` 3단계(화면 QA)와 9단계(가상 고객 실험)를 구현한다. 설계 원본은 `bot-loop/bot-record`의 `areas/03-ui-qa/README.md`, `areas/09-virtual-users/README.md`.

## 언어

- 규칙 코드(단언 보호 검사기, 서버 로그 판정, 실패 원인 집계, 기록)는 Go. 다른 bot-loop 저장소와 `record` 패키지를 공유하기 위함
- 화면 테스트는 TypeScript(`e2e/`). Playwright Test Agents(planner, generator, healer)는 `@playwright/test`에만 있음

## 하는 일

- TC를 사람용과 에이전트용으로 나누고, 사람이 승인한 에이전트용 TC만 실행한다
- healer는 선택자 수정만 제안한다. 보호 경로에서 단언 변경이나 `test.skip`·`test.fixme` 추가가 나오면 실패로 집계한다
- TC가 선언한 기대 서버 이벤트(메서드, 경로, 상태, 이벤트 이름)를 서버 로그와 대조해 통과·실패·판정 불가와 근거 로그를 남긴다
- TC마다 trace와 영상을 증거로 남긴다
- 실패 원인을 제품 버그 / 자동화 버그 / 환경 장애 / flaky 4종으로 분류해 집계한다
- 가상 고객 실험: 자체 호스팅(로컬) 모델만으로 페르소나를 실행해 사용자가 막힌 지점을 모으고, 실제 신호와 겹치는 정도를 측정한다. 겹침이 사전 기준을 넘기 전까지 결과는 가설로 표시한다

## 하지 않는 일

- 단언과 기대값 작성·수정. 에이전트는 초안 PR만 낸다
- 결과 확정과 TC 승인. 사람이 한다
- 고객 화면·행동 기록을 외부 모델로 보내는 일

## 폴더

| 경로 | 내용 | 상태 |
|---|---|---|
| `.github/workflows/ci.yml` | 이 저장소 CI(Go). Playwright job은 이슈로 추가 | 있음 |
| `cmd/demo/` | 데모 서버 실행. `--addr 127.0.0.1:<포트> --log <파일>` | 있음 |
| `serverlog/` | 서버 로그 한 줄의 형식 | 있음 |
| `cmd/assertguard/` | 보호 경로 단언·skip 변경 검사기 | 계획 |
| `judge/` | 서버 로그 대조 판정 | 계획 |
| `triage/` | 실패 원인 분류와 집계 | 계획 |
| `tc/` | 사람용·에이전트용 TC 정의(YAML) | 계획 |
| `e2e/` | Playwright 프로젝트(TypeScript), `e2e/expect/`는 사람만 수정 | 계획 |
| `demo/` | 로컬 확인용 데모 웹앱과 구조화 서버 로그 | 있음 |
| `experiments/virtual-users/` | 가상 고객 실험 | 계획 |
| `docs/` | 설계 메모, 측정 결과. v0.1 구현 계약은 `docs/design/v0.1.md` | 있음 |

## 데모 서버

```sh
go run ./cmd/demo --addr 127.0.0.1:20930 --log out/manual/_raw/server.jsonl
```

- 화면 `/`(상품 목록), `/cart`, `/checkout`. API와 이벤트 이름은 `docs/design/v0.1.md` #1 절
- `--addr`과 `--log`는 필수. 로그 파일이 이미 있으면 종료 코드 1

## 권한 경계

원칙: 에이전트(LLM) 프로세스는 변경 권한 토큰을 갖지 않고 bot-guard 샌드박스 안에서만 실행한다. 이 저장소에는 bot-approval로 보내는 변경 동작이 없다.

| 프로세스 | 모델 | 갖는 토큰 | 들어오는 신뢰할 수 없는 입력 |
|---|---|---|---|
| Playwright 테스트 실행 | 없음 | 없음 | 웹 페이지 |
| Test Agents(planner, generator, healer) | 있음 | 모델 자격 증명만. GitHub 토큰 없음. bot-guard 샌드박스(쓰기는 `e2e/` 작업 사본, 네트워크는 데모 주소와 모델 API) | 웹 페이지 내용, 접근성 트리, 테스트 출력 |
| `assertguard`, `judge`, `triage` | 없음(규칙 코드) | CI 기본 `contents: read` | git diff, 서버 로그 |
| 가상 고객 실행기 | 있음(로컬 모델만) | 없음. 샌드박스 네트워크는 로컬 모델과 데모 주소만 | 웹 페이지 |

- 에이전트의 변경은 작업 사본의 diff로만 나오고 PR은 사람이 올린다. 단언 변경은 `assertguard`와 사람 라벨을 거친다

## 다른 저장소와 연결

- `bot-record`: 실행마다 `record.Span`을 남기고 봇 ID를 `reconcile` 기대 목록에 등록한다. 가상 고객 실행은 `bot.data_scope=customer`로 남기고, 기록 검사가 외부 모델 사용을 거부한다
- `bot-approval`: 쓰지 않는다. TC 승인과 단언 변경 승인은 사람이 GitHub PR 리뷰와 CODEOWNERS로 처리한다
- `bot-guard`: Test Agents와 가상 고객 실행기를 가두는 샌드박스 런처

## 검증

```sh
gofmt -l .
go vet ./...
golangci-lint run ./...
go test -race ./...
```

`e2e/`가 생기면 `npm ci`, `npx tsc --noEmit`, `npx playwright test`를 더한다.

## 확인한 것과 못 한 것

- 확인한 것: 데모 API 응답과 로그 형식(`go test -race ./...`, macOS arm64와 CI ubuntu), Chromium에서 담기, 장바구니, 주문 제출 흐름(저장소 밖 임시 스크립트로 한 번)
- 못 한 것: 화면 흐름의 저장소 안 자동 테스트(#2에서 추가), 실제 서비스의 로그 형식. 폴더 표의 `계획` 항목은 코드가 없어 검증을 돌리지 못함
