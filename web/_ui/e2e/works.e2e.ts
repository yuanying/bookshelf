import { expect, test } from "@playwright/test";

test.beforeEach(async ({ context }, info) => {
  await context.setExtraHTTPHeaders({ "X-Test-Writer": info.testId });
});

test("渡し直した後も一行の感想は読んだ版に戻り、点数は版ごと", async ({ page }) => {
  await page.goto("/");
  const book = page.getByRole("region", { name: "住人の作品" }).getByRole("link", { name: /波打ち際.*筆名乙/ });
  await expect(book).toContainText("あなただけ");
  await book.click();
  await expect(page.getByText("あなただけ", { exact: true })).toBeVisible();
  await page.getByRole("link", { name: "読む", exact: true }).click();
  const body = () => page.frames().find(frame => frame.url().startsWith("blob:"))!.locator("body");
  const position = page.getByRole("slider", { name: "読んでいる位置" });
  await expect(position).toBeEnabled();
  await body().evaluate(node => {
    const text = Array.from(node.querySelectorAll("div")).find(el => el.textContent?.includes("砂に一行"))!;
    document.getSelection()!.selectAllChildren(text);
  });
  await page.getByRole("button", { name: "引用して感想へ" }).click();
  await page.getByLabel("自分の感想").fill("波が消すまで。");
  await page.reload();
  await page.getByRole("button", { name: "感想", exact: true }).click();
  await expect(page.getByLabel("自分の感想")).toHaveValue("波が消すまで。");
  await expect(page.getByText("作者だけが読めます")).toBeVisible();
  // Another tab removed the stored draft; reconfirmation must keep the open editor.
  await page.evaluate(() => {
    for (const key of Object.keys(localStorage)) if (key.startsWith("bookshelf.draft.")) localStorage.removeItem(key);
  });
  expect((await page.request.post("/demo/open?chosen")).ok()).toBeTruthy();
  await page.getByRole("button", { name: "感想を送る" }).click();
  await expect(page.getByText("あなた・筆名乙・筆名甲が読めます")).toBeVisible();
  await expect(page.getByLabel("感想の公開範囲")).toHaveValue("all");
  expect((await page.request.post("/demo/open")).ok()).toBeTruthy();
  await page.getByRole("button", { name: "感想を送る" }).click();
  await expect(page.getByRole("alert")).toContainText("公開範囲");
  await expect(page.getByText("家の全員が読めます")).toBeVisible();
  await expect(page.getByLabel("自分の感想")).toHaveValue("波が消すまで。");
  await page.getByLabel("感想の公開範囲").selectOption("author");
  const posted = page.waitForResponse(r => r.url().endsWith("/reviews") && r.status() === 201);
  await page.getByRole("button", { name: "感想を送る" }).click();
  await expect(page.getByText("波が消すまで。", { exact: true })).toBeVisible();
  const review = await (await posted).json();
  expect(review.audience).toBe("owner");
  expect((await page.request.post("/demo/reply/" + review.id)).ok()).toBeTruthy();
  expect((await page.request.post("/demo/publish")).ok()).toBeTruthy();
  await page.getByTitle("本の詳細").click();
  await expect(page.getByRole("link", { name: "第2版を読む" })).toBeVisible();
  const comment = page.getByRole("article").filter({ hasText: "波が消すまで。" });
  await expect(comment.getByText("作者の返事")).toBeVisible();
  await expect(comment.getByText("潮が満ちるまでの短い手紙です。")).toBeVisible();
  await comment.getByRole("link", { name: "引用した行へ" }).click();
  await expect(position).toBeEnabled();
  await expect(body()).toContainText("砂に一行");
  await expect(page.getByTitle("本の詳細")).toContainText("第1版");
  await page.getByTitle("本の詳細").click();
  await page.getByRole("spinbutton", { name: "第1版の点数" }).fill("0");
  await page.getByRole("button", { name: "第1版の点数を保存" }).click();
  await expect(page.getByText("0 点", { exact: true })).toBeVisible();
  await expect(page.getByRole("spinbutton", { name: "第2版の点数" })).toHaveValue("");
});

test("古い位置が無効で引用が二か所にあるときは行を推測せず引用を示す", async ({ page }) => {
  const id = "works:a:試作 1.0";
  const response = await page.request.post("/api/works/" + encodeURIComponent(id) + "/reviews", {
    data: { version: 2, audience: "house", quote: "。", position: "epubcfi(/6/9998!/4/2:0)", body: "二度の句点。" },
  });
  const { id: review } = await response.json();
  await page.goto("/?" + new URLSearchParams({ read: id, version: "2", review }));
  await expect(page.getByText(/引用した行を特定できない/)).toBeVisible();
  await expect(page.getByRole("blockquote")).toHaveText("。");
});

test("覚え書きは検索や引用に出さず、ネタバレのリンクからだけ開き本文の位置に戻る", async ({ page }) => {
  await page.goto("/?collection=works");
  await page.getByRole("link", { name: /空の瓶/ }).click();
  await page.getByRole("link", { name: "第2版を読む" }).click();
  const position = page.getByRole("slider", { name: "読んでいる位置" });
  await expect(position).toBeEnabled();
  await page.keyboard.press("/");
  await page.getByLabel("本文を検索").fill("裏の筋書き");
  await page.getByLabel("本文を検索").press("Enter");
  await expect(page.getByText("0 件", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "閉じる" }).click();
  const frame = () => page.frames().find(frame => frame.url().startsWith("blob:"))!;
  const before = await position.inputValue();
  await frame().getByText(/ネタバレ/).click();
  await expect(page.getByRole("button", { name: "本文に戻る" })).toBeVisible();
  await frame().getByText("裏の筋書き").selectText();
  await expect(page.getByRole("button", { name: "引用して感想へ" })).toHaveCount(0);
  await expect(position).toHaveValue(before);
  await page.getByRole("button", { name: "本文に戻る" }).click();
  await expect(page.getByRole("button", { name: "本文に戻る" })).toHaveCount(0);
  await expect(frame().getByText(/ネタバレ/)).toBeVisible();
});
