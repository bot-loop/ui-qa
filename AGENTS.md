# 작업 규칙

- 언어: 규칙 코드는 Go, 화면 테스트(`e2e/`)만 TypeScript다. Playwright Test Agents와 `@playwright/test` 러너가 Node에만 있고 Go 포트(playwright-go)에는 Test Agents와 테스트 러너가 없다. Rust는 격리·권한 경계(변경 토큰을 쥐는 실행기, 샌드박스), 적대적 입력 파서(바이너리·자체 형식), 메모리 제약이 있는 상주 데몬일 때만 쓰고, 그런 코드는 `bot-guard`에 둔다.
- 에이전트(LLM) 프로세스는 변경 권한 토큰을 갖지 않는다. 읽기 전용 도구만 쓰고, 변경은 `bot-approval` 승인 → `bot-guard` 실행으로만 간다. README 「권한 경계」 표를 바꾸는 변경은 사람 리뷰어 2명의 승인을 받는다.
- 판정은 규칙 코드가 한다. 통과·실패는 서버 로그 대조로 정하고, 모델이 쓴 "정상입니다" 같은 문장은 판정 근거로 쓰지 않는다.
- 단언(`expect`)과 `e2e/expect/` 기대값은 사람이 정한다. 에이전트가 단언을 지우거나 약하게 바꾸거나, `test.skip`·`test.fixme`·`test.only`를 넣거나, 검증 단계 선택자를 비슷한 다른 요소로 바꾸면 실패로 본다.
- healer 결과는 선택자 수리 제안으로만 쓴다. healer가 낸 변경도 `assertguard`를 통과해야 한다.
- TC 승인과 결과 확정은 사람이 한다. 승인되지 않은 에이전트용 TC는 실행 대상에 넣지 않는다.
- 고객 화면, 행동 기록, 가상 고객 실행 입력은 외부 모델로 보내지 않는다. 입력 가림을 기본값으로 둔다.
- 모든 실행은 `bot-record`의 `record.Span`으로 남기고 `Validate`를 통과해야 한다.
- 토큰, 사내 주소, 사내 자료, 실제 고객 데이터는 넣지 않는다. 데모와 테스트는 `demo/`의 합성 데이터만 쓴다. 로컬 서버는 `127.0.0.1`에 포트를 적어 띄운다.
- 검증 순서: `gofmt -l .` → `go vet ./...` → `golangci-lint run ./...` → `go test -race ./...` → (`e2e/`가 있으면) `npx tsc --noEmit` → (저장소 루트) `go run ./cmd/uiqa tc lint` → `go run ./cmd/uiqa run --run <실행 id> --seed-when-empty` → 리뷰. 돌려 보지 못한 것은 README의 「확인한 것과 못 한 것」에 적는다.
- 이슈 제목은 `[영역] 대상 + 작업 명사`, 본문은 개조식(배경 / 할 일 / 완료 조건 / 선행). 커밋과 PR에 이슈 번호를 넣는다.
