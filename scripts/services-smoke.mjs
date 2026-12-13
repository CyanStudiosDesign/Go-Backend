import fs from "node:fs";
import assert from "node:assert/strict";
import crypto from "node:crypto";
if (!process.env.CYAN_PLATFORM_TEST_CONFIG)
  throw Error(
    "Use a disposable backend with captured SMTP and mock S3; see RELEASING.md. Set CYAN_PLATFORM_TEST_CONFIG.",
  );
const env = JSON.parse(fs.readFileSync(process.env.CYAN_PLATFORM_TEST_CONFIG));
const base = process.env.CYAN_PLATFORM_TEST_URL || "http://127.0.0.1:8201";
let cookie = "";
async function call(
  path,
  { method = "GET", data, body, expected = 200, admin = true, token } = {},
) {
  const headers = {};
  if (admin && cookie) headers.Cookie = cookie;
  if (token) headers.Authorization = "Bearer " + token;
  if (data !== undefined) {
    headers["Content-Type"] = "application/json";
    body = JSON.stringify(data);
  }
  const res = await fetch(base + path, { method, headers, body });
  const text = await res.text();
  let result;
  try {
    result = JSON.parse(text);
  } catch {
    result = text;
  }
  assert.equal(res.status, expected, `${method} ${path}: ${text}`);
  return { data: result, response: res };
}
for (let i = 0; i < 100; i++) {
  try {
    await call("/health");
    break;
  } catch {
    await new Promise((r) => setTimeout(r, 200));
  }
}
const login = await call("/auth/login", {
  method: "POST",
  data: { email: env.GB_ADMIN_EMAIL, password: env.GB_ADMIN_PASSWORD },
});
cookie = login.response.headers.get("set-cookie").split(";")[0];
const suffix = Date.now(),
  p = "p" + suffix,
  c = "c" + suffix,
  t = "t" + suffix;
const table = (name, columns) =>
  call("/tables", { method: "POST", data: { name, columns }, expected: 201 });
await table(p, [
  { name: "tenant", type: "TEXT", required: true },
  { name: "code", type: "TEXT", required: true },
  { name: "name", type: "TEXT" },
]);
await table(c, [
  { name: "tenant", type: "TEXT" },
  { name: "code", type: "TEXT" },
  { name: "old_id", type: "INTEGER" },
]);
const fk = async (table, name, columns, reference_table, reference_columns) =>
  call(`/tables/${table}/constraints`, {
    method: "POST",
    data: {
      name,
      kind: "foreign_key",
      columns,
      reference_table,
      reference_columns,
    },
  });
await fk(c, "old_ref" + suffix, ["old_id"], p, ["id"]);
await call(`/tables/${p}/primary-key`, {
  method: "PUT",
  data: { columns: ["tenant", "code"] },
});
await fk(c, "compound_ref" + suffix, ["tenant", "code"], p, ["tenant", "code"]);
let up = await call(`/api/${p}/upsert`, {
  method: "POST",
  data: {
    on_conflict: ["tenant", "code"],
    values: { tenant: "a", code: "one", name: "first" },
  },
});
assert(up.data.created);
const id = up.data.id;
await Promise.all(
  Array.from({ length: 10 }, (_, i) =>
    call(`/api/${p}/upsert`, {
      method: "POST",
      data: {
        on_conflict: ["tenant", "code"],
        values: { tenant: "a", code: "one", name: "v" + i },
      },
    }),
  ),
);
assert.equal((await call(`/api/${p}`)).data.length, 1);
let row = (
  await call(`/api/${p}/by-key`, {
    method: "POST",
    data: { operation: "read", key: { tenant: "a", code: "one" } },
  })
).data;
assert.equal(row.id, id);
await call(`/api/${p}/by-key`, {
  method: "POST",
  data: {
    operation: "update",
    key: { tenant: "a", code: "one" },
    values: { name: "updated" },
  },
});
const child = (
  await call(`/api/${c}`, {
    method: "POST",
    data: { tenant: "a", code: "one", old_id: id },
    expected: 201,
  })
).data;
const relations = (await call(`/tables/${c}/relationships`)).data;
const rel = relations.find((r) => r.columns?.length === 2);
assert(rel);
row = (await call(`/api/${c}/${child.id}?expand=${rel.name}`)).data;
assert.equal(row.expand[rel.name].name, "updated");
const reverse = (await call(`/tables/${p}/relationships`)).data.find(
  (r) => r.columns?.length === 2,
);
assert.equal(
  (await call(`/api/${p}/${id}?expand=${reverse.name}`)).data.expand[
    reverse.name
  ].length,
  1,
);
await call(`/tables/${p}/primary-key`, {
  method: "PUT",
  data: { columns: ["id"] },
});
await call(`/tables/${p}/primary-key`, {
  method: "PUT",
  data: { columns: ["tenant", "code"] },
});
const schema = (await call("/tables/schema")).data;
const plan = (
  await call("/tables/schema/diff", { method: "POST", data: schema })
).data;
assert.deepEqual(plan.changes, []);
await call("/tables/schema/apply", {
  method: "POST",
  data: { schema, current_hash: plan.current_hash, allow_destructive: true },
});
await table(t, [
  { name: "owner", type: "UUID" },
  { name: "state", type: "TEXT" },
  { name: "name", type: "TEXT" },
]);
const settings = (await call("/auth/config")).data;
await call("/auth/config", {
  method: "PUT",
  data: {
    ...settings,
    enabled: true,
    allow_login: true,
    allow_registration: true,
    allow_passwordless: true,
    redirect_urls: ["http://localhost:3000/auth/callback"],
  },
});
const users = [];
for (const n of ["a", "b"]) {
  const email = `${n}${suffix}@example.com`;
  await call("/api/auth/register", {
    method: "POST",
    admin: false,
    data: { email, password: env.GB_ADMIN_PASSWORD },
    expected: 201,
  });
  users.push(
    (
      await call("/api/auth/login", {
        method: "POST",
        admin: false,
        data: { email, password: env.GB_ADMIN_PASSWORD },
      })
    ).data,
  );
}
const [a, b] = users;
assert(a.access_token);
const pol = ["create", "read", "update", "delete"].map((operation) => ({
  role: "authenticated",
  operation,
  mode: "all",
  condition: {
    $and: [{ owner: { eq: "$auth.id" } }, { state: { eq: "open" } }],
  },
}));
await call(`/tables/${t}/policies`, { method: "PUT", data: pol });
const privateRow = (
  await call(`/api/${t}`, {
    method: "POST",
    admin: false,
    token: a.access_token,
    data: { owner: a.user.id, state: "open", name: "visible" },
    expected: 201,
  })
).data;
await call(`/api/${t}`, {
  method: "POST",
  admin: false,
  token: a.access_token,
  data: { owner: b.user.id, state: "open" },
  expected: 403,
});
assert.equal(
  (await call(`/api/${t}`, { admin: false, token: b.access_token })).data
    .length,
  0,
);
await call(`/api/${t}/${privateRow.id}`, {
  method: "PATCH",
  admin: false,
  token: a.access_token,
  data: { state: "closed" },
  expected: 403,
});
assert.equal(
  (
    await call(`/api/${t}/${privateRow.id}`, {
      admin: false,
      token: a.access_token,
    })
  ).data.state,
  "open",
);
const ac = new AbortController();
const stream = await fetch(base + `/api/${t}/realtime`, {
  headers: { Authorization: "Bearer " + a.access_token },
  signal: ac.signal,
});
assert.equal(stream.status, 200);
const reader = stream.body.getReader(),
  dec = new TextDecoder();
let buffer = "";
const events = [];
let closed = false;
const pump = (async () => {
  try {
    while (!closed) {
      const { done, value } = await reader.read();
      if (done) break;
      buffer += dec.decode(value, { stream: true });
      let idx;
      while ((idx = buffer.indexOf("\n\n")) >= 0) {
        const frame = buffer.slice(0, idx);
        buffer = buffer.slice(idx + 2);
        const data = frame.split("\n").find((l) => l.startsWith("data:"));
        if (data)
          events.push({
            ...JSON.parse(data.slice(5)),
            type: frame
              .split("\n")
              .find((l) => l.startsWith("event:"))
              ?.slice(6)
              .trim(),
          });
      }
    }
  } catch {}
})();
const wait = async (predicate) => {
  for (let i = 0; i < 100; i++) {
    if (predicate()) return;
    await new Promise((r) => setTimeout(r, 50));
  }
  assert.fail("event timeout " + JSON.stringify(events));
};
await wait(() => events.some((e) => e.type === "resync"));
const live = (
  await call(`/api/${t}`, {
    method: "POST",
    data: { owner: a.user.id, state: "open", name: "streamed" },
    expected: 201,
  })
).data;
await wait(() => events.some((e) => e.type === "create" && e.id === live.id));
await call(`/api/${t}`, {
  method: "POST",
  data: { owner: b.user.id, state: "open", name: "secret" },
  expected: 201,
});
await call(`/api/${t}/${live.id}`, {
  method: "PATCH",
  data: { state: "closed" },
});
await wait(() => events.some((e) => e.type === "delete" && e.id === live.id));
assert(!JSON.stringify(events).includes("secret"));
closed = true;
ac.abort();
await pump;
for (const provider of ["local", "s3"]) {
  const bucket = provider + suffix;
  await call("/admin/storage/buckets", {
    method: "POST",
    data: {
      id: bucket,
      provider,
      public: false,
      max_bytes: 1024,
      mime_types: ["text/plain"],
    },
  });
  const form = new FormData();
  form.append(
    "file",
    new Blob(["hello bucket"], { type: "text/plain" }),
    "hello.txt",
  );
  const object = (
    await call(`/api/storage/v1/buckets/${bucket}/objects`, {
      method: "POST",
      admin: false,
      token: a.access_token,
      body: form,
      expected: 201,
    })
  ).data;
  assert(object.id);
  const path = "/api/storage/v1/objects/" + object.id;
  await call(path, { admin: false, token: b.access_token, expected: 404 });
  assert.equal(
    (await call(path, { admin: false, token: a.access_token })).data,
    "hello bucket",
  );
  const signed = (
    await call(path + "/sign", {
      method: "POST",
      admin: false,
      token: a.access_token,
      data: { expires_in: 30 },
    })
  ).data;
  assert.equal(
    (await call(signed.path, { admin: false })).data,
    "hello bucket",
  );
  await call(signed.path + "x", { admin: false, expected: 401 });
  await call(path, { method: "DELETE", admin: false, token: a.access_token });
  await call(signed.path, { admin: false, expected: 404 });
}
const email = `newmagic${suffix}@example.com`;
await call("/api/auth/magic/request", {
  method: "POST",
  admin: false,
  data: { email, redirect_to: "http://localhost:3000/auth/callback" },
  expected: 202,
});
let message;
for (let i = 0; i < 100; i++) {
  try {
    message = JSON.parse(fs.readFileSync(env.GB_DATA_DIR + "/mail.json")).find(
      (m) => m.includes(email),
    );
    if (message) break;
  } catch {}
  await new Promise((r) => setTimeout(r, 100));
}
assert(message);
const token = message.match(/#token=([^&\s]+)/)[1];
const magic = (
  await call("/api/auth/magic/confirm", {
    method: "POST",
    admin: false,
    data: { token },
  })
).data;
assert.equal(magic.user.email, email);
assert(magic.user.email_verified);
console.log(
  "Passed: primary-key changes with inbound FK, compound expansion in both directions, 10 concurrent upserts, keyed CRUD, schema roundtrip, conditional write rollback and cross-user isolation, committed SSE events, private local/S3 objects and signed URL revocation, passwordless signup.",
);
