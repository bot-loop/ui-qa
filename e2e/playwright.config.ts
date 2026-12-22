import { mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { defineConfig, devices } from '@playwright/test';

// worker 프로세스도 이 파일을 다시 읽는다. ??= 로 처음 정한 실행 id를 그대로 쓴다.
const runID = (process.env.UIQA_RUN_ID ??= `local-${Date.now()}`);
if (!/^[a-z0-9][a-z0-9-]{0,39}$/.test(runID)) {
  throw new Error(`UIQA_RUN_ID 형식 오류: ${JSON.stringify(runID)}`);
}

// 대상은 로컬 데모뿐이다. 호스트는 바꾸지 않는다.
const host = '127.0.0.1';
const port = process.env.UIQA_PORT ?? '20930';
// 숫자가 아닌 값(예: 80@다른호스트)이 URL의 호스트와 셸 명령을 바꾸지 못하게 한다.
if (!/^[0-9]{1,5}$/.test(port)) {
  throw new Error(`UIQA_PORT 형식 오류: ${JSON.stringify(port)}`);
}
const baseURL = `http://${host}:${port}`;

const runDir = `../out/${runID}`;
mkdirSync(join(import.meta.dirname, runDir, '_raw'), { recursive: true });
const demo = process.env.UIQA_DEMO_BIN ?? 'go run ../cmd/demo';

export default defineConfig({
  testDir: './tests',
  outputDir: `${runDir}/_raw/artifacts`,
  reporter: [['list'], ['json', { outputFile: `${runDir}/_raw/report.json` }]],
  forbidOnly: true,
  retries: 0,
  failOnFlakyTests: true,
  use: {
    baseURL,
    trace: 'on',
    video: 'on',
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
  webServer: {
    command: `${demo} --addr ${host}:${port} --log ${runDir}/_raw/server.jsonl`,
    url: `${baseURL}/healthz`,
    reuseExistingServer: false,
    timeout: 120_000,
  },
});
