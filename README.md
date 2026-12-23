# OpenGymVault
A simple but scalable and extremely customizable gym tracker.

> [!WARNING]
> OpenGymVault is in active development, things might break. They shouldn't but they might, if they do please create an issue and I'll try to fix them as soon as possible. Do not rely on this project to store any kind of valuable information.  

## What does it do?
At its core its just a REST API to modify a database. You save your gym sessions so you can retrieve them later and get stats about them to enhance your gym experience. There's also a client_s field(which stands for client stuff, I know, very sophisticated) which stores whatever json blob you provide. This can be used by clients to expand open-gym-vault's functionality. For example, someone might want to make a gameified client, so they could store ranks, pets or whatever they want in that field and retrieve it later.

> [!NOTE]
> OpenGymVault is on a very early stage of development and client_s isn't used to its full potential. The idea for the future is to modularize it more so forking and adapting OpenGymVault to your necessities is trivial or altogether unnecessary.

## Why does this exist?
I didn't want to pay $90/year for one of the millions of saas apps on the App Store. They're essentially just gym-themed excel spreadsheets, so I'm making my own. It's also the perfect opportunity for me to take a shot at building something actually production ready, it's simple and it's something I would use almost every day.

## Features
- Full OpenAPI spec at /openapi.json and interactive redocly docs at /openapi
- Save your sessions with their exercises, rests and anything else you do in them
- Workout templates: save them once, then pull, edit or delete them at any time
- Progressive overload: set a rate per template activity(like 1.25kg every two sessions, or reps first and then weight) and get your next workout already filled in
- Stats to build graphs with: progress per exercise, personal records, streaks, plateaus and more
- Persistence through a Postgres database
- Redis based rate limiter, supports multiple replicas
- Authorization with Bearer token or cookie supported

## How do templates work?
Save a template with POST /templates:
```json
{
  "name": "Push day",
  "user_notes": "Go slow on the way down",
  "activities": [
    {
      "activity_type": "exercise",
      "exercise_id": "exr_c40a0f0e5f156d42a860a7376e212b79",
      "reps": 8,
      "weight": 60,
      "progression": {
        "every_sessions": 2,
        "reps_increment": 2,
        "max_reps": 12,
        "weight_increment": 2.5
      }
    },
    { "activity_type": "rest", "duration_seconds": 90 }
  ]
}
```

When it's time to train, GET /templates/{id}/next returns the workout with the progression already applied. Add the start and end times, change whatever you did differently and send it to POST /sessions. For a free workout, just leave template_id out.

progression is optional and there are three ways to use it:
- Only weight_increment: the weight goes up every every_sessions sessions.
- Only reps_increment: the reps go up instead, until max_reps if you set it.
- Both: the reps go up until max_reps, then the weight goes up and the reps start over.

It follows what you actually lifted, not what it suggested. If you went heavier or lighter than planned, the next workout continues from there.

| Endpoint | What it does |
|---|---|
| GET /templates | List your templates (add ?full=true to include their activities) |
| POST /templates | Save a template |
| GET /templates/{id} | Get a template |
| PUT /templates/{id} | Replace a template, activities included |
| DELETE /templates/{id} | Delete a template, the sessions you did with it are kept |
| GET /templates/{id}/next | Get your next workout |

## What stats are there?
| Endpoint | What it does |
|---|---|
| GET /stats/exercises/{id}/progress | One point per session with the top weight, estimated 1RM, volume, reps and sets, ready for a graph |
| GET /stats/exercises/{id}/records | Heaviest weight, best estimated 1RM, best session volume and most reps at each weight |
| GET /stats/exercises | Totals, average effort and average rest per exercise, most trained first |
| GET /stats/overview | Totals and averages of all your training |
| GET /stats/activity | Sessions, time and volume per week or month (?interval=month) |
| GET /stats/consistency | Weekly streaks and average sessions per week |
| GET /stats/plateaus | Exercises you haven't improved at in the last 5 sessions (?sessions=5) |
| GET /stats/templates/{id} | How many times you've done a template, with the time and volume of each session |
| GET /stats/personal_record/{id} | Just the heaviest weight |

progress, exercises, overview, activity and templates accept from and to to limit the dates. activity and consistency accept tz (like Europe/Madrid) to know when your weeks start, it's UTC by default.

The estimated 1RM uses the Epley formula, so take it with a grain of salt on sets with a lot of reps. Sets with 0 reps are ignored.

## Want to build a client?
Check out the [client guide](/docs/client-guide.md). It explains how to log in, save workouts, use templates, draw graphs and store your own data.

## What did I build it with?
- Languages: Go for basically everything, SQL for migrations and queries(that sqlc translates into go code) and YAML for the openapi spec(that oapi-codegen translates into go code)
- Tools: sqlc(takes my handwritten SQL queries and generates a Go code layer so I never have to touch SQL inside Go), golang-migrate(applies the migrations), oapi-codegen(does the same but with the openapi.yml specification. It forces my code to follow it, if it doesn't, the program doesn't compile, usually), docker compose and makefile.

## How to set it and run it?
With docker compose:
1. Create a directory and cd into it
2. Create a .env file with your database password(everything else is optional and has sensible defaults in the compose file below):
```
  POSTGRES_PASSWORD=YOUR_DB_PASSWORD_GOES_HERE
``` 

> [!NOTE]
> The password is only applied when the database is initialized for the first time. Run `ALTER ROLE opengymvault WITH PASSWORD 'new-password';` inside the postgres container and update your .env if you want to change it later.

3. Create a docker-compose.yml file like this one:
```
name: opengymvault

services:
  migrate:
    image: ghcr.io/javiermm8/opengymvault:latest
    entrypoint: ["/migrate"]
    command: ["up"]
    restart: "no"
    environment:
      DATABASE_URL: postgres://opengymvault:${POSTGRES_PASSWORD:?create a .env file with POSTGRES_PASSWORD first}@postgres:5432/${POSTGRES_DB:-opengymvault}?sslmode=disable
    depends_on:
      postgres:
        condition: service_healthy

  app:
    image: ghcr.io/javiermm8/opengymvault:latest
    restart: unless-stopped
    environment:
      DATABASE_URL: postgres://opengymvault:${POSTGRES_PASSWORD:?create a .env file with POSTGRES_PASSWORD first}@postgres:5432/${POSTGRES_DB:-opengymvault}?sslmode=disable
      REDIS_ADDR: redis:6379
      HTTP_ADDR: ":8080"
      RATE_LIMIT_AUTH: ${RATE_LIMIT_AUTH:-5}
      RATE_LIMIT_DEFAULT: ${RATE_LIMIT_DEFAULT:-100}
      # Comma-separated IPs/CIDRs of reverse proxies you control.
      # Leave empty unless running behind nginx/Caddy/etc.
      TRUSTED_PROXIES: ${TRUSTED_PROXIES:-}
      # Comma-separated origins of web clients hosted somewhere else, like https://app.example.com
      ALLOWED_ORIGINS: ${ALLOWED_ORIGINS:-}
    ports:
      - "${HTTP_PORT:-8080}:8080"
    depends_on:
      migrate:
        condition: service_completed_successfully
      postgres:
        condition: service_healthy
      redis:
        condition: service_healthy

  postgres:
    image: postgres:18-alpine
    restart: unless-stopped
    environment:
      POSTGRES_USER: opengymvault
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD:?create a .env file with POSTGRES_PASSWORD first}
      POSTGRES_DB: ${POSTGRES_DB:-opengymvault}
    volumes:
      - pgdata:/var/lib/postgresql
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U opengymvault"]
      interval: 5s
      timeout: 5s
      retries: 5

  redis:
    image: redis:8-alpine
    restart: unless-stopped
    volumes:
      - redis-data:/data
    healthcheck:
      test: ["CMD-SHELL", "redis-cli ping | grep PONG"]
      interval: 5s
      timeout: 5s
      retries: 5

volumes:
  pgdata:
  redis-data:

```
4. Then, run  `docker compose pull && docker compose up -d`

### Upgrading from v0.1.0
Run the same command, migrations are applied automatically. If you use the API directly, there are some breaking changes:
- POST /new_session is now POST /sessions and POST /new_exercise is now POST /exercises.
- Sessions no longer have a session_type, they have an optional template_id instead. The session_type of your existing sessions is moved to their client_s.

## Screenshots
_(Obviously dummy credentials)_

/openapi:
![](/docs/assets/openapi.png)

/auth/register example:
![](/docs/assets/register.png)

The rate limiter surviving an attack:
![](/docs/assets/rate_limiter.png)

The session cookie saved in a browser:
![](/docs/assets/cookie.png)
