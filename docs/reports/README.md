# 주간 보고

- 이 폴더에는 실제 실행으로 만든 보고 `<주>.md`만 둠. 고정 자료로 만든 보고는 `weekly/testdata/`
- 지표 정의는 [README](../../README.md) 「주간 보고」, 계약은 [v0.2 #13](../design/v0.2.md)
- 주는 UTC 기준 ISO 8601 주. `2026-W52`는 2026-12-21T00:00:00Z부터 한 주

## 1. 모으기

사람이 자기 계정으로 받음. artifact 보관 기간이 14일이라 주가 끝난 뒤 7일 안에 받음

```sh
week=out/weekly/2026-W52
gh run list -R bot-loop/ui-qa --workflow ci.yml --created 2026-12-21..2026-12-28 --limit 500 --json databaseId -q '.[].databaseId' |
while read -r id; do
  gh run download "$id" -R bot-loop/ui-qa -p 'ui-qa-evidence-*' -D "$week/$id" || echo "$id 받지 못함"
done
```

- 날짜를 하루 넓게 받아도 `selection.json`의 `started_at`으로 거름
- 받지 못한 실행은 보고에 나오지 않음. 출력된 id를 보고 이유를 확인

## 2. 확정

```sh
go run ./cmd/uiqa triage report --week 2026-W52 --runs out/weekly/2026-W52
```

- 「확정할 실패」의 증거를 보고 `triage/2026-W52.yaml`에 원인을 적어 PR로 올림. 형식은 README 「확정 절차」
- 환경 탓 실패는 `uiqa env-draft`로 묶음별 초안을 만들고 `triage/bugs/environment.yaml`에 등록함. 순서는 [환경 버그](../environment-bugs.md) 「고치는 순서」

## 3. 보고

```sh
go run ./cmd/uiqa weekly --week 2026-W52 --runs out/weekly/2026-W52 --out docs/reports/2026-W52.md
```

- 주가 끝나기 전에는 만들지 않음(종료 코드 2)
- 있는 파일은 덮지 않음(4). 확정이 늘어 다시 만들 때는 앞 파일을 지우고 실행
- 만든 보고를 PR로 올림
