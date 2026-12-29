"use strict";

const step = { hash: "#/new", root: ".s3-page", ready: ".s3-vrow.is-on", tables: ["新建"] };
async function selectVanilla(page) {
  await page.click('.s3-play[data-play="vanilla"]');
  await page.waitForSelector(".s3-pick.is-two .s3-vrow.is-on");
}
async function configure(page) {
  await selectVanilla(page);
  await page.click("#wnav .wbtn-next");
  await page.waitForSelector(".s3-g-port input");
}

module.exports = [
  { ...step, name: "core" },
  { ...step, name: "vanilla", act: selectVanilla },
  { ...step, name: "config", act: configure },
  { ...step, name: "invalid", async act(page) {
    await configure(page);
    await page.fill(".s3-g-port input", "0");
    await page.waitForSelector(".s3-g-port .is-bad");
  } },
  { ...step, name: "access", async act(page) {
    await configure(page);
    await page.click("#nw-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".np-root");
  } },
];
