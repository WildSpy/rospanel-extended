import assert from "node:assert/strict";
import test from "node:test";
import { parseRuleList } from "./ruleList.ts";

const re = String.raw`regexp:(^|\.)rutor\.[a-z]{2,6}$`;

test("a list copied out of an Xray config", () => {
  assert.deepEqual(
    parseRuleList(String.raw`"geosite:category-ads-all",
"ext:geosite_RU.dat:ru-available-only-inside",
"regexp:.*\\.ru$",
"regexp:(^|\\.)rutor\\.[a-z]{2,6}$",
"full:[www.fast-torrent.ru](https://www.fast-torrent.ru)",
"geosite:category-ads-all"`),
    [
      "geosite:category-ads-all",
      "ext:geosite_RU.dat:ru-available-only-inside",
      String.raw`regexp:.*\.ru$`,
      re,
      "full:www.fast-torrent.ru",
    ],
  );
});

test("quoted, but unescaped already", () => {
  assert.deepEqual(parseRuleList(`"${re}"`), [re]);
});

test("the same on one line, as a text input flattens it", () => {
  assert.deepEqual(parseRuleList(String.raw`["a.com","regexp:(^|\\.)rutor\\.[a-z]{2,6}$"]`), ["a.com", re]);
});

test("plain lines, comments and commas", () => {
  assert.deepEqual(parseRuleList(`# mine\na.com, b.com\r\n${re},keyword:tracker\n\n`), [
    "a.com",
    "b.com",
    re,
    "keyword:tracker",
  ]);
});

test("one typed entry stays as it is", () => {
  for (const e of [re, "example.com", "2001:db8::/32", "iplist:russia/vk"])
    assert.deepEqual(parseRuleList(e), [e]);
  assert.deepEqual(parseRuleList(String.raw`regexp:.*\\.ru$`), [String.raw`regexp:.*\.ru$`]);
  assert.deepEqual(parseRuleList("  "), []);
});
