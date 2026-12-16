import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { execFileSync } from "node:child_process";
import test from "node:test";

const manifest = JSON.parse(readFileSync(new URL("./openclaw.plugin.json", import.meta.url)));
test("declares both runtime tools and the user-invocable Find My skill in the package", () => {
  assert.deepEqual(manifest.contracts.tools, ["findmy_people", "findmy_person"]);
  assert.deepEqual(manifest.skills, ["./skills"]);
  const skill = readFileSync(new URL("./skills/findmy/SKILL.md", import.meta.url), "utf8");
  assert.match(skill, /^name: findmy$/m);
  assert.match(skill, /^user-invocable: true$/m);
  const [pack] = JSON.parse(execFileSync("npm", ["pack", "--dry-run", "--ignore-scripts", "--json"], { cwd: new URL(".", import.meta.url), encoding: "utf8" }));
  const paths = pack.files.map(file => file.path);
  assert.ok(paths.includes("openclaw.plugin.json"));
  assert.ok(paths.includes("skills/findmy/SKILL.md"));
});
