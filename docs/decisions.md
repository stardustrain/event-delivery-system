# 결정 기록

범용 Go 템플릿의 선택과 그 비용. 근거는 1차 출처(계획 문서)에 둔다.

## 선택

- **코어는 stdlib-only.** Docker/Redis를 코어 기본 의존성으로 두면
  배치·라이브러리 프로젝트에 불필요한 의존이 생긴다. 대신 인프라를
  `examples/http-redis`의 독립 모듈로 분리해, 배치/라이브러리는 코어만
  쓰고 첫 서버 프로젝트는 예제로 실행 경로를 검증한다.
- **의존성 역전 (DI는 생성자 인자로).** 범용 DI 컨테이너를 도입하지
  않는다. 코어는 `New(source Source)`처럼 구체 구현을 인자로 받고, 앱은
  인터페이스만 의존한다. 컨테이너는 신규 의존과 학습 비용, 테스트에서
  컨테이너를 fake로 대체하는 부담을 만들며, 이 예에서는 단순 생성자
  주입으로 충분하다.
- **불필요한 계층을 두지 않는다.** 공개 API가 필요 없는 기능은
  `internal`에 둔다. 루트/공개 하위 패키지는 공개 API가 필요할 때만
  만든다.
- **depguard로 import 경계를 강제.** 코드는 컴파일되지만 역참조가
  depguard에서 실패하도록, 음성 검사까지 검증한다.
- **Go 소스는 주석이 없다.** 라인·블록 주석, `//go:build`·`//go:generate`
  ·`//go:embed`·`//nolint` 지시어까지 모두 금지한다. 주석은 코드를 읽는
  대신 유지되는 산물을 만들고, 지시어는 검사 정책을 우회한다.
  `internal/cmd/commentlint`가 소스 루트를 순회해 위반 시 비영수 종료하며,
  `task lint`가 golangci-lint 전에 이를 실행한다.
- **전역 도구는 쓰지 않는다.** Task(`v3.54.0`)와 golangci-lint(`v2.15.0`)는
  버전 고정으로 `go run`한다. Task가 PATH에 없으면
  `go run github.com/go-task/task/v3/cmd/task@v3.54.0`로 실행하고,
  로컬 설치는 임시 `GOBIN`에 둔 뒤 Taskfile 변수로 덮어쓴다.

## 테스트 전략

상시 모킹 도구를 추가하지 않고 표준 `testing`으로 충분하다.

- **fake**: 인터페이스가 작고 구현이 단순할 때. `internal/app` 테스트가
  `fakeSource`로 `Source`를 구현한다.
- **race detector**: 공유 상태를 가질 때 `go test -race ./...`로 검사한다.
  `memory.Source`는 방어적 복사 후 불변이므로 잠금 없이 쓰기 때문에, 잠금을
  다시 두지 않는다.
- **fuzzing**: 입력 구문 파서, 정규식, 직렬화 등 외부 입력을 처리할 때
  `func FuzzXxx`로 추가한다. 현재 코어는 간단한 키 조회라 fuzz 대상이
  작아 기본으로 두지 않는다.
- **synctest** (`testing/synctest`): 동시성 타이밍을 결정적으로 제어해야
  할 때. readiness의 유한 deadline은 `context.WithTimeout`으로 검증하고
  별도 fake가 ctx.Done()을 관찰하도록 테스트한다.

## 채팅 확장 참고

앱 스펙 확정 전 결정한다.

- **Redis Pub/Sub**: 전달 보장은 at-most-once이다. 구독자가 단절된 동안
  발행된 메시지는 손실되므로, 단절 중 손실을 허용할 수 없거나 재생·확인
  응답이 필요한 경로에서는 Redis Streams를 사용한다.
- **Redis 세션 메타데이터**: Redis는 수명 짧은 세션·출석(presence)
  메타데이터를 담당한다. WebSocket 연결 객체 자체는 프로세스 내에 살며
  Redis에 두지 않는다. 저장 위치와 만료 정책은 앱 스펙에 따라 정한다.
- **프로세스 내 연결**: 서버는 Redis 클라이언트 하나를 소유하고
  `Close()`로 정리한다. 컨테이너는 프로세스 1개다.

## 출처

Go 1.27.4 릴리스/도구체인/모듈 레이아웃, Go 인터페이스·Context 지침,
golangci-lint depguard·버전 고정, Go testing/race/fuzzing/synctest/vuln,
go-redis, Redis Pub/Sub 전달 보장·Streams, Compose 시작 조건, Docker
멀티스테이지 빌드. 상세 URL은
`docs/superpowers/plans/2026-11-23-go-template.md`의 1차 출처에 있다.
주석 금지는 `go/parser`·`go/scanner` 표준 문서에, Task는
`github.com/go-task/task` 문서에 근거한다.
