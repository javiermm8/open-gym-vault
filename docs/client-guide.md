# Building a client for OpenGymVault
This guide covers what you need to build an app, a bot or a script on top of the API. It explains how things fit together, for every field of every endpoint use the reference in your own server: interactive docs at `/openapi` and the spec at `/openapi.json`, which you can also use to generate a client.

- [Quick start](#quick-start)
- [The basics](#the-basics)
- [Authentication](#authentication)
- [Exercises](#exercises)
- [Saving a workout](#saving-a-workout)
- [Templates and progression](#templates-and-progression)
- [Stats and graphs](#stats-and-graphs)
- [Storing your own data in client_s](#storing-your-own-data-in-client_s)
- [Errors and rate limits](#errors-and-rate-limits)

## Quick start
A whole training cycle in JavaScript, with no dependencies. It runs as is on Node 18 or newer against a local server.

```js
const BASE = process.env.OGV_URL ?? "http://localhost:8080";
let token;

async function api(method, path, body) {
  const res = await fetch(BASE + path, {
    method,
    headers: {
      ...(body && { "Content-Type": "application/json" }),
      ...(token && { Authorization: `Bearer ${token}` }),
    },
    body: body && JSON.stringify(body),
  });
  if (res.status === 204) return null; // nothing to return
  const text = await res.text();
  if (!res.ok) {
    throw Object.assign(new Error(JSON.parse(text).error), { status: res.status });
  }
  return JSON.parse(text);
}

// 1. Create an account and log in
const username = "demo" + Date.now().toString(36).slice(-6);
await api("POST", "/auth/register", { username, display_name: "Demo", password: "correct horse" });
({ token } = await api("POST", "/auth/login", { username, password: "correct horse" }));

// 2. Create an exercise and a template that uses it
const bench = await api("POST", "/exercises", { name: "Bench press" });
const template = await api("POST", "/templates", {
  name: "Push day",
  activities: [
    {
      activity_type: "exercise",
      exercise_id: bench.id,
      reps: 8,
      weight: 60,
      progression: { every_sessions: 1, weight_increment: 2.5 },
    },
    { activity_type: "rest", duration_seconds: 90 },
  ],
});

// 3. Get the next workout, let the user train, and save what they did
async function train(start) {
  const workout = await api("GET", `/templates/${template.id}/next`);
  let clock = start.getTime();
  const activities = workout.activities.map(({ duration_seconds, ...activity }) => {
    const start_time = new Date(clock).toISOString();
    clock += (duration_seconds ?? 40) * 1000; // use the real times in your app
    return { ...activity, start_time, end_time: new Date(clock).toISOString() };
  });
  return api("POST", "/sessions", {
    template_id: workout.template_id,
    start_time: start.toISOString(),
    end_time: new Date(clock).toISOString(),
    activities,
  });
}
await train(new Date("2026-10-01T18:00:00Z"));
await train(new Date("2026-10-03T18:00:00Z"));

// 4. Draw a graph with the progress
const progress = await api("GET", `/stats/exercises/${bench.id}/progress`);
for (const point of progress) console.log(point.date, point.top_weight, point.estimated_1rm);
```

The second session is 2.5kg heavier than the first one, the server took care of the progression.

## The basics
- Everything is JSON. Send `Content-Type: application/json`.
- **Units**: weights are in kg with two decimals (more are rounded) and durations are in seconds. If your user prefers pounds, convert in the client.
- **Dates** are RFC 3339 and need a timezone: `2026-10-01T18:00:00Z` or `2026-10-01T20:00:00+02:00`. Without one you get a 400. Responses may use a different offset than the one you sent, so always parse them and never compare them as text. In a URL, encode the `+` as `%2B` or just use `Z`.
- **Empty fields are left out** of responses instead of being null. A free workout has no `template_id` at all.
- **Unknown fields are ignored**, so a typo in an optional field fails silently. If something isn't being saved, check its name first.
- **IDs** are strings with a prefix that tells you what they are: `usr_`, `exr_`, `ses_`, `act_`, `tpl_` and `tac_`. Treat them as opaque.

Lists return a summary by default: the id, `client_s` and the name, or the `template_id` and `start_time` for sessions. Add `?full=true` for everything else. There's no pagination yet, so cache what you can.

## Authentication
Register with POST /auth/register and log in with POST /auth/login:
```json
{ "username": "javier", "password": "correct horse" }
```

You get back a `token`. Send it in every request as `Authorization: Bearer <token>`.

- Usernames can have up to 30 characters and display names up to 40.
- Passwords need at least 8 characters, and can't be longer than 72 bytes. Most characters are one byte, but accents and emojis take more.
- Tokens last 30 days, and every request you make with one renews it. Someone who uses your app every month never has to log in again. `expires_at` in the login response doesn't account for renewals, so don't log users out based on it: wait for a 401.
- Each login creates its own token, so users can be logged in on many devices.
- POST /auth/logout revokes only the current token. POST /auth/change_password revokes all of them, including the one you used, so send the user back to the login screen.
- Store the token somewhere safe, like the Keychain or the Keystore. It gives full access to the account.

### Web clients
Login also sets an `opengymvault_token` cookie, so you don't have to touch the token at all. Keep in mind:
- The cookie is `HttpOnly`, `Secure` and `SameSite=Lax`. It needs HTTPS (most browsers make an exception for localhost).
- It's renewed with every request, just like the token.
- By default, a web client has to be served from the same origin as the API. To host it somewhere else, whoever runs the server has to add its origin to `ALLOWED_ORIGINS`, like `ALLOWED_ORIGINS=https://app.example.com`.
- From another origin, the cookie only works if both share the same domain, like app.example.com and api.example.com, and you use `credentials: "include"` in fetch. Otherwise use the token. With `ALLOWED_ORIGINS=*` you always need the token.

### The user's profile
GET /users/me returns it and PATCH /users/me changes it. Fields you don't send stay the same, and `null` clears `bio`, `sex`, `birthday` and `client_s`. If the new username is taken you get a 409.

## Exercises
There are two kinds: global ones, shared by everyone on the server, and the custom ones each user creates. GET /exercises returns both. With `?full=true`, only the custom ones have a `user_id`.

```json
{ "name": "Bench press", "alternative_names": ["BP"], "explanation": "Keep your shoulder blades together" }
```

POST /exercises creates a custom one. If the user already has one with that exact name you get a 409. Exercises can't be edited or deleted yet, so ask for confirmation before creating one.

## Saving a workout
A session is a workout, and its activities are what happened in it, in order. Send it all at once with POST /sessions when the user finishes:

```json
{
  "template_id": null,
  "start_time": "2026-10-01T18:00:00Z",
  "end_time": "2026-10-01T18:45:00Z",
  "overall_perceived_effort": 7,
  "burned_cals": 320,
  "user_notes": "Felt strong",
  "activities": [
    {
      "activity_type": "exercise",
      "exercise_id": "exr_c40a0f0e5f156d42a860a7376e212b79",
      "reps": 8,
      "weight": 62.5,
      "perceived_effort": 8,
      "start_time": "2026-10-01T18:00:00Z",
      "end_time": "2026-10-01T18:00:40Z"
    },
    {
      "activity_type": "rest",
      "start_time": "2026-10-01T18:00:40Z",
      "end_time": "2026-10-01T18:02:10Z"
    }
  ]
}
```

**One activity is one set.** Three sets of bench press are three `exercise` activities, usually with a `rest` between them.

| activity_type | exercise_id | reps and weight | Use it for |
|---|---|---|---|
| exercise | Required | Required | A set. For bodyweight exercises send `"weight": 0` |
| rest | Not allowed | Not allowed | The rest after a set. Stats give it to the set right before it |
| other | Optional | Optional | Anything else, like cardio. Describe it in `client_s`. It doesn't count for stats |

- `start_time` and `end_time` are required in the session **and** in each activity.
- Efforts go from 1 to 10. A rest can't have one.
- Weights have to be under 10000kg.
- The order of the array is the order of the workout. You get it back as `sort_order`.
- `total_time_seconds` and `total_weight` are calculated by the server.
- Log a failed attempt with `"reps": 0`. Stats ignore those.

**Sessions can't be edited.** To fix one, delete it with DELETE /sessions/{id} and send it again.

**Be careful when retrying.** If the connection drops you can't know if the session was saved, and sending it again would duplicate it. Before retrying, look for a session with the same `start_time` in GET /sessions. If your app works offline, putting your own id in `client_s` makes this easier, since it's in the summary too.

## Templates and progression
A template is a planned workout. Its activities work like the ones in a session, except that they have no start and end times and that every target (`reps`, `weight` and `duration_seconds`) is optional.

| Endpoint | What it does |
|---|---|
| GET /templates | List them |
| POST /templates | Save one |
| GET /templates/{id} | Get one with its activities |
| PUT /templates/{id} | Replace it |
| DELETE /templates/{id} | Delete it. Its sessions are kept as free workouts |
| GET /templates/{id}/next | Get the next workout |

### Editing
PUT replaces the whole template: get it, change what you need and send everything back. Optional fields you leave out are cleared, and `activities` is always required. The ids of the activities change with every edit, so don't store them.

### Progression
Each `exercise` activity can have one:

| Goal | progression |
|---|---|
| Add 1.25kg every two sessions | `{"every_sessions": 2, "weight_increment": 1.25}` |
| Add a rep every session, up to 15 | `{"every_sessions": 1, "reps_increment": 1, "max_reps": 15}` |
| Reps first, then weight | `{"every_sessions": 1, "reps_increment": 2, "max_reps": 12, "weight_increment": 2.5}` |

The last one goes from the `reps` of the template up to `max_reps`, then adds weight and starts over. It needs both numbers, and `max_reps` has to be the higher one.

### The next workout
GET /templates/{id}/next returns the workout with the progression applied. It doesn't save anything, so you can call it as many times as you want. To turn it into a session:
1. Show it to the user and let them change anything.
2. Add `start_time` and `end_time` to each activity and to the session.
3. Send it to POST /sessions. Keep the `template_id`, that's what links it to the progression.

If the template has no target weight or reps for an exercise, they'll be missing here too. Ask the user, because a session needs them.

How it decides:
- It continues from **what the user lifted last time**, not from what it suggested.
- It goes up once they've repeated the same weight (and reps, if those progress too) for `every_sessions` sessions in a row.
- Sets are matched by position: the second bench press set of the session is compared to the second one of the template. An extra warm-up set at the start shifts them all, so log warm-ups as `other` or add them to the template.
- Changing the weight of a set in the template restarts its progression from the new weight. Renaming the template or changing anything else about it doesn't, except changing the reps of a set that only progresses in reps.

## Stats and graphs
For a progress graph use GET /stats/exercises/{id}/progress. There's one point per session, oldest first:
```json
[
  {
    "session_id": "ses_44d734f091458dba706df84d0458c6c3",
    "date": "2026-10-01T18:00:00Z",
    "top_weight": 62.5,
    "top_weight_reps": 8,
    "estimated_1rm": 79.17,
    "volume": 1500,
    "total_reps": 24,
    "sets": 3
  }
]
```

Which field to draw:
- `estimated_1rm` is the best default. It goes up when the user adds reps **or** weight, while `top_weight` looks flat for weeks if they're progressing in reps. It's an estimate (Epley formula), less accurate with a lot of reps.
- `volume` (weight × reps, added up) shows how much work they did.
- `top_weight_reps` or `total_reps` for bodyweight exercises. With no weight, the other three are always 0.

| Screen | Endpoint |
|---|---|
| Exercise detail | /stats/exercises/{id}/progress and /stats/exercises/{id}/records |
| Home or profile | /stats/overview and /stats/consistency |
| Bar chart or calendar | /stats/activity?interval=week or month |
| Exercise ranking | /stats/exercises, already sorted by number of sets |
| Template detail | /stats/templates/{id} |
| "Time for a change" hints | /stats/plateaus?sessions=5 |

- **Dates**: overview, activity, exercises, progress and templates accept `from` (included) and `to` (not included).
- **Send the user's timezone** as `tz` in activity and consistency, like `?tz=Europe/Madrid`. It decides which week a workout belongs to, and it's UTC by default. In JavaScript it's `Intl.DateTimeFormat().resolvedOptions().timeZone`. Weeks start on Monday.
- **No data** gives you an empty list or zeros. Averages and records are left out when there's nothing to calculate them from.
- activity includes the empty weeks between the first and the last session, so you don't have to fill the gaps. It doesn't add the ones after the last session.
- The current streak still stands if the user hasn't trained yet this week.

## Storing your own data in client_s
Users, exercises, sessions, activities, templates and their activities all have a `client_s` field where you can store any JSON object. The server never looks inside. Use it for whatever your app needs and the API doesn't have: colors, icons, superset groups, ranks...

- It has to be an object, not a list or a plain value.
- Writing it **replaces it completely**. Read it, change your part and send it all back.
- Other clients may be using it too. Put your data under a key with the name of your app and leave the rest alone:
```json
{ "client_s": { "my_app": { "color": "red", "superset": 1 } } }
```
- Only users and templates can be edited, so in exercises and sessions it stays the way you created it.
- `client_s` of the activities of a template is included in the next workout. If you don't remove it, it ends up in the session, which is usually what you want.
- Sessions from before templates existed have their old `session_type` in here.

## Errors and rate limits
Errors look like this:
```json
{ "error": "name is required" }
```
The text is meant for developers and can change. Decide what to do based on the status code:

| Code | What it means | What to do |
|---|---|---|
| 204 | It worked and there's nothing to return. GET /exercises, /sessions and /templates use it when the list is empty | Don't try to parse the body |
| 400 | Something in the request is wrong | Fix it, retrying won't help |
| 401 | The token is missing or no longer valid, or the password is wrong | Send the user to the login screen, unless it came from login or change_password |
| 403 | It doesn't exist or it belongs to someone else. The API doesn't tell you which | Remove it from your cache |
| 409 | That username or exercise name is taken | Ask for another one |
| 429 | Too many requests | Wait the seconds in the `Retry-After` header |
| 500 | The server failed | Retry GET requests after a while. Be careful with POST, see [Saving a workout](#saving-a-workout) |

You may also see a 404 or a 405 while developing: the path or the method is wrong.

By default there's a limit of 100 requests per minute, and of 5 per minute for login and register together. They're counted by IP, so everyone on the same network shares them, and whoever runs the server can change them.
