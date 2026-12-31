# Smart-To-Do

A small to-do backend I built for myself. It looks like any to-do list. The
part worth looking at is in three places: sending the same request ten times
makes one task, a 9:00 task stays at 9:00 when the clocks change, and every
action can be undone. There is a test for each.

The app is meant to keep the day short. A task is typed in plain words, the
today list never holds more than three, and anything unfinished drops back to
the inbox the next morning with no red mark.

![The board, with a today list, an add box and the inbox](docs/screenshot.png)

**Live demo:** https://smart-to-do-demo.onrender.com — a shared demo account, one tap to sign in. On the free plan the first load can take a moment while the service wakes up.

## Running it

You need Docker.

```
docker compose up --build
```

That starts PostgreSQL and the server on port 8080, and runs the schema on the
way up. Open http://localhost:8080 for the page: sign up, then type tasks in
plain words. The card shows how each line was read, so a wrong date is easy to
spot. The keyboard works on its own: n to add, enter to finish the top task, z
to undo.

The same endpoints are there to use directly:

```
# sign up and sign in
curl -s localhost:8080/signup -d '{"email":"me@example.com","password":"password123","time_zone":"America/Chicago"}'
TOKEN=$(curl -s localhost:8080/login -d '{"email":"me@example.com","password":"password123"}' | jq -r .token)

# add a task from one line of text (a request key is required)
curl -s localhost:8080/tasks -H "Authorization: Bearer $TOKEN" \
  -H "Idempotency-Key: $(uuidgen)" -d '{"text":"pay rent every 1st"}'

# see today
curl -s localhost:8080/today -H "Authorization: Bearer $TOKEN"
```

## The three hard parts

**Adding twice.** On a bad signal the page may send the same new task again.
Each add carries a request key. If the server has already answered that key it
returns the first answer and makes nothing new, and it refuses a used key sent
with a different body. This follows Stripe's approach to idempotent requests.
The test sends the same request ten times at once and checks that one task
exists: `internal/store/store_test.go`, `TestIdempotentAddUnderConcurrency`.

**Daylight saving.** A repeat rule lands on calendar days, which have no time
zone, so working out the next day is plain arithmetic. Turning a day and a time
such as 9:00 into a real moment is done separately and late, by the rules of
RFC 5545: a wall time that does not exist on the morning the clocks go forward
is read with the offset from before the gap, and a wall time that happens twice
in the autumn is read as its first occurrence. The tests cover both days, the
31st of a month that has no 31st, and 29 February: `internal/repeat/repeat_test.go`.

**Undo.** Every change is written with the task's values before it and after
it, in the same transaction as the change. Undo writes a new event that puts
the old values back, and it refuses when the task has changed since that action
rather than overwriting the newer state. Tests in `internal/task/event_test.go`
and `internal/store/store_test.go`.

## What I chose against

Go rather than Java or Python, because Go is on my resume with only class work
behind it and I wanted something real behind it.

PostgreSQL rather than SQLite, for real dates with time zones and for safe
writes from two devices.

A table of tasks and a table of events, rather than only the current state, so
that undo and history come almost for free.

Plain rules to read "pay rent every 1st", rather than a language model, because
they are fast, work offline, and can be tested. The server shows how it read
the line so I can correct it.

## Layout

- `internal/task` holds the rules with no database and no web: the states, the
  limit of three, and undo.
- `internal/repeat` turns a rule and a time zone into the next date and a real
  moment.
- `internal/parse` reads one line of text into a task.
- `internal/store` holds all the SQL. Every query is scoped to one owner.
- `internal/api` turns HTTP requests into store calls and gives every error the
  same shape.
- `cmd/server` wires it together.

## Tests

The rules in `task`, `repeat` and `parse` run with no database:

```
go test ./internal/task/ ./internal/repeat/ ./internal/parse/
```

The `store` and `api` tests need a database. Point them at one and run:

```
TEST_DATABASE_URL='postgres://postgres:pass@localhost:5432/smarttodo?sslmode=disable' go test ./...
```

CI runs all of this against a PostgreSQL service on every push.

## The morning job

Once a day the app does two things in the background: it drops whatever is left
in the today list back to the inbox, with no red mark, and it creates the copies
of repeating tasks that have come due. Both are done by `cmd/morning`, a small
command separate from the server:

```
DATABASE_URL='postgres://...' go run ./cmd/morning
```

Run it from a scheduler once an hour. It handles each user only in the first
hour of their own day, using their time zone, so an hourly schedule touches
everyone once. Set `FORCE=1` to run every user now, for a manual run. Running it
again the same day is safe: it moves nothing new and makes no duplicate copy,
because a repeat copy is unique on its rule and its day in the database.

## Deploying

The Dockerfile builds a single static binary, and `docker compose up` runs it
with PostgreSQL, so any host that runs a container can run this.

`render.yaml` is a Render Blueprint: connect the repo on render.com and it
builds the web service from the Dockerfile. The server reads the port from
`PORT` when a host sets one, and `ADDR` otherwise.

For the database, use a free Neon project (neon.com) rather than a Render free
PostgreSQL. Render deletes a free database about 44 days after it is created, so
a demo link would go dead in a month or two; a Neon free database stays put. It
sleeps after a few minutes idle and wakes on the next request, the same way the
free web service does. Create the Neon project, copy its connection string (it
ends in `?sslmode=require`), and paste it as `DATABASE_URL` when Render asks
during Blueprint setup.

### Public demo

With `DEMO=1` the server seeds a shared demo account on start and resets it to
that clean state every night at midnight (`DEMO_TZ`, default UTC). The reset is
a goroutine inside the server, so it needs no separate scheduler. This keeps a
day of visitor sign-ups and edits from piling up on a free database. The page
offers a one-tap "Try the demo" sign-in, from `GET /demo`, which returns the
shared account only when `DEMO=1` (set `DEMO_EMAIL` and `DEMO_PASSWORD` to
change it). Treat it as a shared scratch space, not private storage.

## Still to come

A public host and a domain (the Render and Neon accounts are mine to create),
and a p95 latency figure measured against the running demo.
