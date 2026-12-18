import { expect, test } from "@playwright/test";

test("検索結果から本を開き、他の人の感想を残して自分の感想を編集・削除できる", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("searchbox").fill("月の庭");
  await page.getByRole("button", { name: "検索", exact: true }).click();
  await page.getByRole("link", { name: /月の庭/ }).click();
  await expect(page.getByRole("heading", { name: "月の庭" })).toBeVisible();
  await expect(page.getByRole("link", { name: "EPUB", exact: true })).toHaveAttribute("href", /\/api\/items\/[^/]+\/download\?format=epub$/);

  const editor = page.getByRole("textbox", { name: "自分の感想" });
  await editor.fill("庭に行ってみたい。");
  await page.getByRole("button", { name: "保存" }).click();
  await expect(page.getByText("庭に行ってみたい。", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "編集" }).click();
  await editor.fill("月が満ちる夜に、あの庭を歩いてみたい。");
  await page.getByRole("button", { name: "保存" }).click();
  await expect(page.getByText(/月が満ちる夜に/)).toBeVisible();
  await page.reload();
  await expect(page.getByText(/月が満ちる夜に/)).toBeVisible();
  page.once("dialog", dialog => dialog.accept());
  await page.getByRole("button", { name: "削除" }).click();
  await expect(editor).toBeEmpty();
  await page.reload();
  await expect(editor).toBeEmpty();
  await expect(page.getByText("最後の手紙が好き。")).toBeVisible();
});

test("yukkuri の絞り込みと並びを順位指定の EPUB に引き継ぐ", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("link", { name: "yukkuri", exact: true }).click();
  await page.getByLabel("著者").fill("青井");
  await page.getByLabel("開始日").fill("2024-01-01");
  await page.getByLabel("終了日").fill("2024-12-31");
  await page.getByLabel("最低評価").fill("5");
  await page.getByLabel("並び順").selectOption("rating");
  await page.getByRole("button", { name: "検索", exact: true }).click();
  await expect(page.getByLabel("並び順")).toHaveValue("rating");
  await page.getByLabel("順位の範囲").check();
  await page.getByLabel("開始順位").fill("2");
  await page.getByLabel("終了順位").fill("3");
  const href = await page.getByRole("link", { name: "EPUB にまとめる" }).getAttribute("href");
  const url = new URL(href ?? "", page.url());
  expect(url.pathname).toBe("/api/bundle.epub");
  expect(Object.fromEntries(url.searchParams)).toEqual({
    collection: "yukkuri", author: "青井", date_from: "2024-01-01", date_to: "2024-12-31",
    min_rating: "5", sort: "rating", rank_from: "2", rank_to: "3",
  });
});
