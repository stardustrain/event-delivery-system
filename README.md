# event-delivery-system (EDS)

EDS는 브라우저 탭마다 WebSocket 연결을 하나씩 유지한다. 연결 요청이 오면 채팅 서버의 `GET /me`로 세션 쿠키를 확인한다. 실제 소켓은 연결을 받은 Go 프로세스에 두고, Redis에는 `user_id`로 연결 ID와 담당 EDS 인스턴스를 찾을 수 있는 정보를 저장한다.

## 1. 채팅 서버와 Redis 준비

Go 1.27.4와 Docker(OrbStack 또는 Docker Desktop)가 필요하다. WebSocket 서버 코드는 `examples/ws-sessions`에 있다.

먼저 `chat-server`를 `127.0.0.1:8080`에 띄운다. 아래는 세 저장소를 `~/workspace` 아래에 둔 경우다. 다른 위치라면 채팅 서버 경로만 바꾼다.

```sh
(cd ~/workspace/chat-server && docker compose -p chat-local -f server/compose.yaml up --build -d --wait)
docker run --rm -d --name chat-local-redis -p 127.0.0.1:6379:6379 redis:8.8.4-alpine
docker exec chat-local-redis redis-cli PING
```

`PONG`이 나오면 Redis가 준비됐다. 이미 위 이름으로 실행 중이라면 `PING`부터 확인한다.

## 2. EDS 실행

EDS 저장소 루트에서 실행하고 이 터미널은 열어 둔다. 아래 포트는 React 개발 서버의 프록시와 맞춘 값이다.

```sh
cd examples/ws-sessions
ADDR=127.0.0.1:8081 CHAT_BASE_URL=http://127.0.0.1:8080 \
  REDIS_ADDR=127.0.0.1:6379 COOKIE_NAME=session EDS_INSTANCE_ID=eds-local \
  go run ./cmd/server
```

다른 터미널에서 `curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8081/ws`를 실행한다. 쿠키가 없으므로 **401**이 정상이다. 브라우저로 연결할 때는 `chat-client`를 `http://127.0.0.1:5173`에서 열고 가입한다. 개발 서버가 `/ws` 업그레이드를 EDS로 전달한다.

## 3. 탭을 열고 닫으며 Redis 확인

클라이언트에 `Connected`가 표시되면 화면의 사용자 ID를 복사한다. 새 터미널에서 아래 `user_id` 값을 실제 ID로 바꿔 실행한다.

```sh
user_id='화면에 표시된 사용자 ID'
docker exec chat-local-redis redis-cli SMEMBERS "eds:user:$user_id"
docker exec chat-local-redis redis-cli SCARD "eds:user:$user_id"
```

같은 브라우저의 두 번째 탭에서 같은 주소를 열면 연결 ID가 두 개가 된다. 탭 하나를 닫고 `SCARD`를 다시 실행하면 `1`, 마지막 탭까지 닫으면 `0`이다. 비정상 종료로 남은 기록에는 현재 TTL이 없다. 접속 상태 전파와 인스턴스 간 Pub/Sub 전달은 후속 범위다.

## 코드와 테스트

| `examples/ws-sessions/` 아래 위치 | 역할 |
| --- | --- |
| `cmd/server` | HTTP, 채팅 서버 인증, Redis, WebSocket 어댑터를 연결한다. |
| `internal/httpapi` · `internal/app` | `/ws` 요청의 Origin과 로그인 세션을 업그레이드 전에 확인한다. |
| `internal/session` · `internal/adapter/redis` | 연결을 등록·조회하고, 종료한 연결의 기록만 정리한다. |

루트의 `task check`는 포맷, race 테스트와 린트를 실행한다. Task가 없으면 `go run github.com/go-task/task/v3/cmd/task@v3.54.0 check`를 쓴다.

전용 PostgreSQL과 Redis로 WebSocket 연결, 탭 간 격리, 오래된 연결 정리, 서버 종료를 검증한다.
저장소 루트에서 아래 명령을 실행한다. `task integration`은 필요한 환경 변수가 없으면 실패한다.
테스트가 만든 계정은 폐기할 PostgreSQL에 저장되며 Redis 정리는 해당 실행의 연결 ID에만 적용된다.

```sh
docker compose -f examples/ws-sessions/compose.yaml -p eds-it up -d --wait
EDS_IT_REDIS=127.0.0.1:26379 \
EDS_IT_DB='postgres://it:it@127.0.0.1:25432/it?sslmode=disable' \
EDS_IT_CHATSRC="$HOME/workspace/chat-server/server" \
go run github.com/go-task/task/v3/cmd/task@v3.54.0 integration
docker compose -f examples/ws-sessions/compose.yaml -p eds-it down -v
```

`EDS_IT_CHATSRC`는 채팅 서버 소스(`cmd/server`, `migrations` 포함)
경로를 가리킨다.

수동 실행을 마치면 EDS 터미널에서 `Ctrl+C`를 누르고 `docker stop chat-local-redis`로 이 예제의 Redis를 종료한다. 채팅 서버까지 종료하려면 `chat-server`에서 `docker compose -p chat-local -f server/compose.yaml stop`을 실행한다.

패키지 경계와 설계 배경은 [WebSocket 세션 설계](docs/superpowers/specs/2026-11-27-websocket-sessions.md)에 있다. 템플릿의 독립적인 HTTP 상태 점검 서버는 [HTTP/Redis 예제](examples/http-redis/README.md)에서 실행할 수 있다.
