import assert from 'node:assert/strict';
import test from 'node:test';
import { siteAssets } from './fetch.mjs';

test('官网的附件去掉安卓安装包，其余原样保留', () => {
  const keep = ['MineDeck.exe', 'minedeck-linux-amd64.tar.gz', 'minedeck-linux-arm64.tar.gz', 'minedeck-companion-forge-1.20.1-0.2.1.jar', 'SHA256SUMS'].map((name) => ({ name }));
  const drop = ['minedeck-android-0.1.0-arm64.apk', 'app-release.APK', 'minedeck.aab'].map((name) => ({ name }));
  assert.deepEqual(siteAssets([drop[0], ...keep, ...drop.slice(1)]), keep);
  assert.deepEqual(siteAssets(undefined), []);
});
