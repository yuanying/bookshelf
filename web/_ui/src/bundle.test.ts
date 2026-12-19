import { expect, test } from "vitest";
import { bundleHref } from "./bundle";

test("上位指定は検索結果の途中からでも先頭から数える", () => {
  const search = new URLSearchParams("collection=yukkuri&sort=rating&cursor=20");
  expect(bundleHref(search, { top: 10 })).toBe("/files/bundle.epub?collection=yukkuri&sort=rating&limit=10");
});

test("途中の順位からでも両端を含めて500件までまとめられる", () => {
  const search = new URLSearchParams("collection=yukkuri");
  expect(bundleHref(search, { from: 101, to: 600 })).toBeTruthy();
  expect(bundleHref(search, { from: 101, to: 601 })).toBeNull();
});

test("逆順の順位ではダウンロードさせない", () => {
  expect(bundleHref(new URLSearchParams("collection=yukkuri"), { from: 7, to: 6 })).toBeNull();
});
