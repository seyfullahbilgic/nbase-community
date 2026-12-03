import assert from "node:assert/strict";
import vm from "node:vm";
import { readFileSync } from "node:fs";
const source = readFileSync(
  new URL("../apps/api/web/studio-boot.js", import.meta.url),
  "utf8",
);
const routes=JSON.parse(readFileSync(new URL("../apps/api/web/studio-routes.json",import.meta.url),"utf8"));
for (const [section, expected] of [
  ...Object.entries(routes),
  ["auth", "/project/default/auth/users"],
  ["overview", "/project/default"],
  ["https://attacker.example.test", "/"],
]) {
  let redirected;
  const nodes = new Map();
  const context = vm.createContext({
    URLSearchParams,
    location: {
      hash: "#nbase_sso=fixture&section=" + encodeURIComponent(section),
      pathname: "/__nbase/open",
      replace: (value) => {
        redirected = value;
      },
    },
    history: { replaceState() {} },
    document: {
      getElementById: (id) => {
        if (!nodes.has(id)) nodes.set(id, {});
        return nodes.get(id);
      },
    },
    fetch: async (path) =>
      path === "/__nbase/info"
        ? {
            json: async () => ({
              platform_url: "https://console.example.test",
              sections:routes,
            }),
          }
        : { ok: true },
  });
  await vm.runInContext(source, context);
  assert.equal(redirected, expected);
}
console.log("PASS: Studio section navigation and open-redirect rejection");
