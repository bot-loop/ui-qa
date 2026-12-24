# 환경 버그

환경 탓 실패를 걸러 내는 데서 끝내지 않고 고칠 버그로 남기는 방법. 명령은 README 「환경 버그 추적」

## 알아야 할 버그

일반적으로 알려진 후보. 이 저장소에서 관찰한 것은 아래 「겪은 사례」에만 적음

| 버그 | 테스트에서 보이는 모습 | 남길 증거 | 고칠 방향 |
|---|---|---|---|
| 메모리 부족으로 파드가 죽음 | 연결 끊김, 5xx | 종료 이유 `OOMKilled` | 메모리 한도 조정. 제품의 메모리 누수인지도 확인 |
| 자원이 모자라 파드가 뜨지 못함 | 시작 전 시간 초과 | `Unschedulable` 이벤트, 대기 시간 | 동시 실행 수나 자원 요청량 조정, 노드 추가 |
| 이미지를 받지 못함 | 시작 전 실패 | `ImagePullBackOff` | 이미지 이름·권한 확인, 노드에 미리 받아 둠 |
| CPU 한도에 걸려 느려짐 | 여러 곳에서 시간 초과 | CPU 제한 지표 | CPU 한도 조정, 동시 실행 수 줄임 |
| 외부 서비스나 DNS 장애 | 여러 테스트가 동시에 실패 | 오류 코드, 실패가 몰린 시각 | 대역으로 바꾸거나 시작 전에 상태 확인 |

아래 셋은 인프라보다 테스트 쪽 버그에 가까움. 겉모습이 같아 함께 다룸

| 버그 | 테스트에서 보이는 모습 | 남길 증거 | 고칠 방향 |
|---|---|---|---|
| 준비 전에 요청을 보냄 | 처음 요청만 연결 거부 | 준비 완료 시각과 첫 요청 시각 | 준비 상태 확인 뒤 시작 |
| 테스트끼리 데이터를 나눠 씀 | 함께 돌릴 때만 실패 | 같이 돈 테스트 목록 | 테스트마다 데이터 분리 |
| 배치가 끝나기 전에 확인함 | 가끔 결과가 없음 | 배치 종료 시각과 확인 시각 | 고정 대기 대신 완료 신호를 기다림 |

- 뒤의 둘은 연결 오류가 없어 규칙이 증상을 붙이지 못함. 후보가 `flaky`나 `product`로 나오고, 사람이 원인을 확인해 확정해야 함

## 증상

`triage classify`가 환경 규칙이 맞은 실패에 붙이는 이름. 증상은 원인이 아님

| `symptom` | 오류 |
|---|---|
| `dns` | `ERR_NAME_NOT_RESOLVED`, `ENOTFOUND`, `EAI_AGAIN` |
| `connection_refused` | `ERR_CONNECTION_REFUSED`, `ECONNREFUSED` |
| `connection_reset` | `ERR_CONNECTION_RESET`·`CLOSED`·`ABORTED`, `ERR_EMPTY_RESPONSE`, `ECONNRESET` |
| `connect_timeout` | `ERR_CONNECTION_TIMED_OUT`, `ERR_TIMED_OUT`, `ETIMEDOUT` |
| `network_unreachable` | `ERR_ADDRESS_UNREACHABLE`, `ERR_NETWORK_CHANGED`, `ERR_INTERNET_DISCONNECTED`, `EHOSTUNREACH` |
| `connection_other` | 그 밖의 `ERR_CONNECTION_*`. `symptom`이 없는 앞 버전의 `triage.json`도 여기로 봄 |
| `navigation_timeout` | 화면 이동과 요청의 시간 초과 |
| `log_unreadable` | 서버 로그를 읽지 못함 |

### 후보와의 관계

- 정한 것: 후보 규칙의 순서는 그대로 둠. 다시 실행해 통과한 실패는 `not_reproduced`가 먼저 맞아 후보가 `flaky`임
- 환경 증거는 후보와 따로 `symptom`으로 보임. 후보가 `flaky`여도 묶음, 초안, 주간 보고에 들어감
- 이유: #63의 실험이 지금 규칙을 고정해 비교함. 순서를 바꾸면 비교 기준이 달라짐
- #63의 결과로 순서를 바꾸게 되면 그때 이 절을 고침

## 등록 파일 `triage/bugs/environment.yaml`

사람만 고침. 없으면 등록한 버그 0개로 봄

```yaml
version: 1
bugs:
  - id: shop-start
    symptom: connection_refused
    issue: https://github.com/example-org/shop/issues/3
    fixed_at: "2026-12-24T09:00:00Z"
    note: 준비되기 전에 요청함
```

| 필드 | 규칙 |
|---|---|
| `id` | 필수. 영문 소문자, 숫자, `-` 40자까지. 증상 이름은 쓸 수 없음 |
| `symptom` | 이 증상의 실패를 모두 이 버그로 봄. 한 증상은 버그 하나에만 적음 |
| `issue` | 고치는 GitHub 이슈 주소 |
| `fixed_at` | 고친 시각. 이 뒤에 시작한 실행에서 또 나면 재발 |
| `note` | 필수. 한 줄 1~200자 |

증상이 없거나 증상이 같은 다른 버그는 확정 파일에서 직접 이음

```yaml
confirmed:
  - {run: 1234567890-2, tc: _run, cause: environment, note: 러너가 멈춤, bug: runner-stopped}
```

## 고치는 순서

1. 한 주의 실행을 받아 `uiqa env-draft`로 묶음별 초안을 만듦
2. 증거를 보고 원인을 확인함. 제품이 원인이면 `product`로 확정
3. 이슈를 올리고 등록 파일에 `id`, `symptom`, `issue`를 적음
4. 고친 뒤 `fixed_at`을 적음
5. 주간 보고의 「고친 뒤 다시 남」을 확인함. 재발이면 `env-draft`가 재발 초안을 만듦
6. 재발한 주의 보고를 만든 뒤 `issue`를 재발 이슈로 바꾸고 `fixed_at`을 지움. 그대로 두면 다음 주에 나지 않았을 때 고친 버그로 보고 보고에서 빠짐

- 환경 버그로 확정해도 그 실행의 실패는 통과로 바뀌지 않음
- 다시 실행해 통과해도 처음 실패 기록은 남음

## 겪은 사례

실행 링크가 있는 것만 적음

- 없음
