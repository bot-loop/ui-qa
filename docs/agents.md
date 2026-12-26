# Test Agents와 healer 제한

계약은 `docs/design/v0.1.md`의 #5 절.

## 정의 파일

| 파일(`e2e/` 아래) | 만드는 것 |
|---|---|
| `.claude/agents/playwright-test-planner.md`, `-generator.md` | `init-agents` 생성물 그대로. 실행은 #10 |
| `.claude/agents/playwright-test-healer.md` | 생성물에 `uiqa agentdefs`로 제한을 넣음 |
| `.mcp.json`, `specs/README.md` | `init-agents` 생성물 |

- 손으로 고치지 않음. CI `e2e` job이 다시 생성해 커밋한 내용과 다르면 실패
- 정의 파일의 지시는 모델이 어길 수 있어 판정에 쓰지 않음. 강제는 아래 「제한을 거는 곳」

## Playwright 버전 갱신

1. `e2e/package.json`의 `@playwright/test` 버전을 바꿈(범위 기호 없이)
2. `(cd e2e && npm install --ignore-scripts)`. 잠금 파일과 `node_modules/`를 바꾸고 설치 스크립트는 실행하지 않음. 옵션은 명령 바로 뒤에 둠(`npm_ci_test.go`)
3. `(cd e2e && npx playwright init-agents --loop=claude)`
4. `go run ./cmd/uiqa agentdefs --dir e2e`
5. 문구가 바뀌어 4가 실패하면 새 healer 정의를 읽고 `agentdef/healer.go`의 표를 고침. `agentdef/testdata/`의 생성 원본도 새 버전으로 바꿈
6. `git diff e2e/`로 planner와 generator의 도구 목록 변화를 읽고 `go test ./...`
7. PR에서 `assertguard`가 `package.json`과 `package-lock.json`의 변경을 `config_changed` 위반으로 냄. README 「승인 절차」대로 승인을 받음

## 제한을 거는 곳

| 층 | 하는 일 | 강제하는 것 |
|---|---|---|
| 정의 파일 | 단언 수정·`test.fixme` 지시를 지우고 도구를 줄임 | 없음(모델이 따라야 함) |
| 샌드박스 | 작업 사본에만 쓰고 GitHub 토큰이 없음 | bot-guard |
| `guard.CheckRepair` | 작업 사본과 base를 비교. 행동 선택자 변경만 통과 | `uiqa heal` |
| `report.Check` | 다시 실행한 결과의 skip, `test.fail`, 재시도를 거부 | `uiqa heal`, `uiqa report-check` |
| CI | PR의 실행 결과를 `report-check`가 다시 봄 | `ci.yml` |

- 단언 변경의 PR 검사(`assertguard gate`)를 돌리는 워크플로는 아직 없음(#4)

## healer 실행

저장소 루트에서 실행.

```sh
export UIQA_RUN_ID=<실행 id>
go build -o /srv/uiqa-demo ./cmd/demo
export UIQA_DEMO_BIN=/srv/uiqa-demo
(cd e2e && npm ci --ignore-scripts)
go run ./cmd/uiqa run --run "$UIQA_RUN_ID" --seed-when-empty   # 실패한 실행을 남김
go build -o bin/uiqa ./cmd/uiqa
bin/uiqa heal --run "$UIQA_RUN_ID" --base HEAD --policy <정책 파일> --launcher <bot-guard 경로>
```

- 정책은 `docs/examples/healer-policy.toml`을 복사해 경로와 실행 id를 바꿈
- 런처에 넘기는 명령. 현재 디렉터리는 작업 사본의 `e2e/`

```text
<launcher> run --policy <파일> -- claude -p --agent playwright-test-healer
  --tools "Read,Edit,Grep,Glob" --setting-sources project
  --strict-mcp-config --mcp-config .mcp.json --max-budget-usd 2 <실패한 TC와 파일 이름>
```

| 결과 | 뜻 | 종료 코드 |
|---|---|---|
| `proposed` | 선택자만 바뀌었고 다시 실행해 모두 통과 | 0 |
| `rejected` | 수리 검사 위반, 또는 다시 실행에 실패·skip·playwright의 0이 아닌 종료 | 1 |
| `no_change` | 바뀐 것이 없거나 실패한 TC가 없음 | 1 |
| 확인 실패 | 런처의 거부(125), 시간 초과(10분), 에이전트 비정상 종료. 작업 사본을 지움 | 3 |
| 다시 실행 거부 | 다시 실행할 목록이 보고서의 테스트와 다르거나 목록을 읽지 못함. 제안을 남기지 않음 | 3 |
| 저장 실패 | `heal.json`, `proposal.patch`를 쓰지 못함 | 4 |

- 산출물은 `out/<실행 id>/_heal/`의 `heal.json`, `proposal.patch`. PR은 사람이 `git apply`로 올림
- 다시 실행은 샌드박스 밖. 수리 검사를 통과한 선택자 리터럴만 옮긴 새 폴더에서 돌림
- 다시 실행하는 테스트는 실패한 실행의 보고서에 있는 것만(`--grep`). 실행 전에 `--list` 결과가 보고서의 테스트와 다르면(제목의 대소문자나 태그만 다른 테스트가 섞임 등) 실행하지 않고 3
- `_heal/work`가 있으면 실행하지 않음. 다시 하려면 `_heal/`을 지움

## 확인하지 못한 것

- 실제 모델로 healer를 실행한 적이 없음. 샌드박스 안 실행과 탈출 시험은 bot-guard#15
- 위 `claude` 플래그 조합의 동작. `-p`에서 `Edit`와 MCP 도구에 권한 허용 옵션이 더 필요한지
- 샌드박스 안 루프백 바인딩, Chromium 실행, `claude`가 홈 디렉터리 없이 도는지
