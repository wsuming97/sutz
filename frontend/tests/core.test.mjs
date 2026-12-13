import { describe, it, beforeEach, afterEach } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { registerHooks } from "node:module";
import { execFileSync } from "node:child_process";

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const FRONTEND_ROOT = path.resolve(__dirname, "..");
const SRC_ROOT = path.join(FRONTEND_ROOT, "src");

// 注册轻量解析钩子，让 node:test 直接导入 frontend/src 真实 TS/TSX 生产代码（零额外依赖）
function resolveCandidateFile(basePath) {
  const candidates = [
    basePath,
    `${basePath}.ts`,
    `${basePath}.tsx`,
    path.join(basePath, "index.ts"),
    path.join(basePath, "index.tsx"),
  ];
  for (const candidate of candidates) {
    if (fs.existsSync(candidate) && fs.statSync(candidate).isFile()) {
      return candidate;
    }
  }
  return null;
}

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier.startsWith("@/")) {
      const target = resolveCandidateFile(path.join(SRC_ROOT, specifier.slice(2)));
      if (target) {
        return { url: pathToFileURL(target).href, shortCircuit: true };
      }
    }
    if (
      (specifier.startsWith("./") || specifier.startsWith("../")) &&
      context.parentURL?.startsWith("file:")
    ) {
      const parentDir = path.dirname(fileURLToPath(context.parentURL));
      const target = resolveCandidateFile(path.resolve(parentDir, specifier));
      if (target) {
        return { url: pathToFileURL(target).href, shortCircuit: true };
      }
    }
    return nextResolve(specifier, context);
  },
  load(url, context, nextLoad) {
    if (url.startsWith("file:") && url.endsWith(".tsx")) {
      const source = fs.readFileSync(fileURLToPath(url), "utf8");
      return {
        format: "module-typescript",
        source,
        shortCircuit: true,
      };
    }
    return nextLoad(url, context);
  },
});

const unitHelper = await import("@/utils/unitHelper");
const dateHelper = await import("@/utils/dateHelper");
const securityHelper = await import("@/utils/securityHelper");
const remainingValue = await import("@/lib/remainingValue");
const recordHelper = await import("@/utils/RecordHelper");
const fillMissingTimePoints = recordHelper.default;
const rpc2Module = await import("@/lib/rpc2");
const rpc2Types = await import("@/types/rpc2");

// ============================================================================
// 1. unitHelper: 消除 new Function RCE + 数值边界 + CSPRNG
// ============================================================================
describe("unitHelper", () => {
  it("stringToBytes safely parses normal values and numeric products", () => {
    assert.equal(unitHelper.stringToBytes("1MB"), 1024 * 1024);
    assert.equal(unitHelper.stringToBytes("128*1024gb"), 128 * 1024 * 1024 ** 3);
    assert.equal(unitHelper.stringToBytes("1e3kb"), 1000 * 1024);
    assert.equal(unitHelper.stringToBytes("6,222,765 MB"), 6222765 * 1024 * 1024);
    assert.equal(unitHelper.stringToBytes("0.5 GiB"), Math.round(0.5 * 1024 ** 3));
    assert.equal(unitHelper.stringToBytes("2048"), 2048);
    assert.equal(unitHelper.stringToBytes(""), 0);
  });

  it("stringToBytes blocks code injection payloads with zero side effects", () => {
    delete globalThis.__pwn__;
    const payloads = [
      "(globalThis.__pwn__=1)gb",
      "alert(1)gb",
      "process.exit(1)gb",
      "Function('globalThis.__pwn__=2')()mb",
      "1+2gb",
      "constructor.constructor('return 1')()kb",
    ];
    for (const payload of payloads) {
      assert.equal(unitHelper.stringToBytes(payload), 0, `payload should return 0: ${payload}`);
    }
    assert.equal(globalThis.__pwn__, undefined, "no arbitrary code executed");
  });

  it("formatBytes and formatSpeed handle negative, zero, sub-1, NaN, Infinity and PB+ values safely", () => {
    assert.equal(unitHelper.formatBytes(0), "0 B");
    assert.equal(unitHelper.formatBytes(-100), "0 B");
    assert.equal(unitHelper.formatBytes(Number.NaN), "0 B");
    assert.equal(unitHelper.formatBytes(Number.POSITIVE_INFINITY), "0 B");
    assert.equal(unitHelper.formatBytes(0.5), "1 B");
    assert.equal(unitHelper.formatBytes(1024), "1.00 KB");
    assert.ok(!unitHelper.formatBytes(1024 ** 7).includes("undefined"));

    assert.equal(unitHelper.formatSpeed(0), "0 B/s");
    assert.equal(unitHelper.formatSpeed(-50), "0 B/s");
    assert.equal(unitHelper.formatSpeed(Number.NaN), "0 B/s");
    assert.equal(unitHelper.formatSpeed(Number.POSITIVE_INFINITY), "0 B/s");
    assert.equal(unitHelper.formatSpeed(0.4), "0 B/s");
    assert.equal(unitHelper.formatSpeed(512), "512 B/s");
    assert.equal(unitHelper.formatSpeed(1024), "1.00 KB/s");
    const pbSpeed = unitHelper.formatSpeed(1024 ** 5);
    assert.ok(pbSpeed.endsWith("PB/s") && !pbSpeed.includes("undefined"), `unexpected PB speed: ${pbSpeed}`);
    const hugeSpeed = unitHelper.formatSpeed(1024 ** 7);
    assert.ok(!hugeSpeed.includes("undefined") && !hugeSpeed.includes("NaN"), `unexpected huge speed: ${hugeSpeed}`);
  });

  it("generateSecureKey produces CSPRNG keys with expected prefix, length, alphabet and uniqueness", () => {
    const keys = new Set();
    for (let i = 0; i < 100; i++) {
      const key = unitHelper.generateSecureKey(32, "komari-");
      assert.match(key, /^komari-[A-Za-z0-9]{32}$/);
      keys.add(key);
    }
    assert.equal(keys.size, 100);
  });

  it("formatBillingCycleLabel formats common and custom billing cycles", () => {
    const t = (key) => key;
    assert.equal(unitHelper.formatBillingCycleLabel(-1, t), "common.once");
    assert.equal(unitHelper.formatBillingCycleLabel(30, t), "common.monthly");
    assert.equal(unitHelper.formatBillingCycleLabel(90, t), "common.quarterly");
    assert.equal(unitHelper.formatBillingCycleLabel(180, t), "common.semi_annual");
    assert.equal(unitHelper.formatBillingCycleLabel(365, t), "common.annual");
    assert.equal(unitHelper.formatBillingCycleLabel(45, t), "45nodeCard.time_day");
  });
});

// ============================================================================
// 2. dateHelper: 无时区漂移 datetime-local 双向转换（含非 UTC 子进程回归）
// ============================================================================
describe("dateHelper", () => {
  it("round-trips UTC ISO <-> datetime-local with zero drift across repeated saves", () => {
    let iso = "2026-12-31T16:30:00.000Z";
    const originMs = Date.parse(iso);
    for (let round = 0; round < 5; round++) {
      const localInput = dateHelper.toLocalDateTimeInputValue(iso);
      assert.match(localInput, /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/);
      iso = dateHelper.fromLocalDateTimeInputValue(localInput);
      assert.equal(Date.parse(iso), originMs, `drift detected at round ${round + 1}`);
    }
  });

  it("round-trips with zero drift under TZ=Asia/Shanghai (+08:00) and TZ=America/New_York (-05:00)", () => {
    const dateHelperUrl = pathToFileURL(path.join(SRC_ROOT, "utils", "dateHelper.ts")).href;
    const probeScript = `
      import assert from "node:assert/strict";
      const { toLocalDateTimeInputValue, fromLocalDateTimeInputValue } = await import(${JSON.stringify(dateHelperUrl)});
      let iso = "2026-06-15T16:00:00.000Z";
      const expected = Date.parse(iso);
      for (let i = 0; i < 5; i++) {
        const localStr = toLocalDateTimeInputValue(iso);
        iso = fromLocalDateTimeInputValue(localStr);
        assert.equal(Date.parse(iso), expected, "timezone drift in TZ=" + process.env.TZ + " round " + i);
      }
      if (process.env.TZ === "Asia/Shanghai") {
        // 2026-06-15T16:00:00Z == 2026-06-16 00:00 CST (+08:00)
        assert.equal(toLocalDateTimeInputValue("2026-06-15T16:00:00.000Z"), "2026-06-16T00:00");
      }
    `;
    for (const tz of ["Asia/Shanghai", "America/New_York"]) {
      execFileSync(process.execPath, ["--input-type=module", "-e", probeScript], {
        env: { ...process.env, TZ: tz },
        stdio: "pipe",
      });
    }
  });

  it("parseExpiryDate handles empty, invalid, SQL-space, epoch seconds and ISO formats", () => {
    assert.equal(dateHelper.parseExpiryDate(""), null);
    assert.equal(dateHelper.parseExpiryDate(null), null);
    assert.equal(dateHelper.parseExpiryDate("not-a-date"), null);
    const parsedIso = dateHelper.parseExpiryDate("2027-01-01T00:00:00Z");
    assert.ok(parsedIso instanceof Date && parsedIso.toISOString() === "2027-01-01T00:00:00.000Z");
    const parsedSql = dateHelper.parseExpiryDate("2027-01-01 08:00:00Z");
    assert.ok(parsedSql instanceof Date && parsedSql.toISOString() === "2027-01-01T08:00:00.000Z");
    const parsedSec = dateHelper.parseExpiryDate(1800000000);
    assert.ok(parsedSec instanceof Date && parsedSec.getTime() === 1800000000 * 1000);
  });
});

// ============================================================================
// 3. remainingValue: 全角 ￥ 与常见货币符号归一化
// ============================================================================
describe("remainingValue", () => {
  it("normalizes full-width ￥ and multi-char currency symbols to ISO codes", () => {
    assert.equal(remainingValue.normalizeCurrencyCode("\uffe5"), "CNY");
    assert.equal(remainingValue.normalizeCurrencyCode("\u00a5"), "CNY");
    assert.equal(remainingValue.normalizeCurrencyCode("$"), "USD");
    assert.equal(remainingValue.normalizeCurrencyCode("HK$"), "HKD");
    assert.equal(remainingValue.normalizeCurrencyCode("NT$"), "TWD");
    assert.equal(remainingValue.normalizeCurrencyCode("C$"), "CAD");
    assert.equal(remainingValue.normalizeCurrencyCode("A$"), "AUD");
    assert.equal(remainingValue.normalizeCurrencyCode("S$"), "SGD");
    assert.equal(remainingValue.normalizeCurrencyCode("CNY"), "CNY");
  });

  it("classifies full-width ￥ nodes as active instead of skipping as unsupported_currency", () => {
    const now = new Date("2026-06-01T00:00:00.000Z");
    const snapshot = remainingValue.buildRemainingValueSnapshot(
      [
        {
          uuid: "cn-1",
          name: "Shanghai CN",
          price: 120,
          billing_cycle: 30,
          currency: "\uffe5",
          expired_at: "2026-06-16T00:00:00.000Z",
        },
        {
          uuid: "expired-1",
          name: "Expired Node",
          price: 50,
          billing_cycle: 30,
          currency: "$",
          expired_at: "2026-05-01T00:00:00.000Z",
        },
        {
          uuid: "free-1",
          name: "Free Node",
          price: 0,
          billing_cycle: 30,
          currency: "$",
          expired_at: "2026-07-01T00:00:00.000Z",
        },
      ],
      now
    );

    assert.equal(snapshot.active.length, 1);
    assert.equal(snapshot.active[0].uuid, "cn-1");
    assert.equal(snapshot.active[0].currencyCode, "CNY");
    assert.ok(Math.abs(snapshot.active[0].remainingValueOriginal - 60) < 0.01);
    assert.equal(snapshot.expired.length, 1);
    assert.equal(snapshot.expired[0].uuid, "expired-1");
    assert.equal(snapshot.skipped.length, 1);
    assert.equal(snapshot.skipped[0].skipReason, "missing_price");
  });
});

// ============================================================================
// 4. RecordHelper: fillMissingTimePoints 防爆 + GPU 除零 + clusterPingRecords 严格等价
// ============================================================================
describe("RecordHelper", () => {
  it("fillMissingTimePoints guards against non-positive interval, invalid dates and huge spans", () => {
    const base = Date.parse("2026-06-01T00:00:00.000Z");
    const normal = [
      { time: new Date(base).toISOString(), cpu: 10 },
      { time: new Date(base + 4 * 3600 * 1000).toISOString(), cpu: 20 },
    ];
    const filled = fillMissingTimePoints(normal, 60, 4 * 3600, 120);
    assert.ok(filled.length >= 230 && filled.length <= 250, `unexpected filled length: ${filled.length}`);

    // intervalSec <= 0 绝不死循环
    assert.deepEqual(fillMissingTimePoints(normal, 0, 3600, 120), normal);
    assert.deepEqual(fillMissingTimePoints(normal, -10, 3600, 120), normal);

    // 非法日期返回空数组
    assert.deepEqual(fillMissingTimePoints([{ time: "invalid" }], 60, null, 120), []);

    // 100 年跨度 + totalSeconds=null 严格钳制 <= 10,000 点，防止浏览器 OOM
    const centurySpan = [
      { time: "1970-01-01T00:00:00.000Z", cpu: 1 },
      { time: "2070-01-01T00:00:00.000Z", cpu: 2 },
    ];
    const clamped = fillMissingTimePoints(centurySpan, 1, null, 10);
    assert.ok(clamped.length > 0 && clamped.length <= 10000, `clamped length out of range: ${clamped.length}`);
  });

  it("liveDataToRecords avoids NaN/Infinity when GPU memory_total is 0", () => {
    const out = recordHelper.liveDataToRecords("node-1", [
      {
        updated_at: "2026-06-01T00:00:00Z",
        cpu: { usage: 12 },
        ram: { used: 100, total: 1000 },
        swap: { used: 0, total: 0 },
        load: { load1: 0.5 },
        disk: { used: 10, total: 100 },
        network: { down: 1, up: 2, totalUp: 3, totalDown: 4 },
        process: 50,
        connections: { tcp: 10, udp: 2 },
        gpu: {
          count: 1,
          average_usage: 0,
          detailed_info: [
            { name: "Mock GPU", usage: 25, memory_used: 0, memory_total: 0, temperature: 45 },
          ],
        },
      },
    ]);
    assert.equal(out.length, 1);
    assert.equal(out[0].gpu_memory, 0);
    assert.equal(out[0].gpu_detailed[0].memory, 0);
    assert.ok(Number.isFinite(out[0].gpu_usage));
  });

  it("clusterPingRecords is strictly equivalent to the original O(N^2) anchor scan algorithm", () => {
    // 原始 O(N^2) 参考实现（与审计前 PingChart.tsx 逻辑完全一致）
    function referenceCluster(data, toleranceMs) {
      const sorted = [...data].sort((a, b) => new Date(a.time).getTime() - new Date(b.time).getTime());
      const grouped = {};
      const anchors = [];
      for (const rec of sorted) {
        const ts = new Date(rec.time).getTime();
        if (!Number.isFinite(ts)) continue;
        let anchor = null;
        for (const a of anchors) {
          if (Math.abs(a - ts) <= toleranceMs) {
            anchor = a;
            break;
          }
        }
        const useTs = anchor ?? ts;
        if (anchor === null) anchors.push(ts);
        if (!grouped[useTs]) {
          grouped[useTs] = { time: new Date(useTs).toISOString() };
        }
        grouped[useTs][rec.task_id] = rec.value < 0 ? null : rec.value;
      }
      return Object.values(grouped).sort(
        (a, b) => new Date(a.time).getTime() - new Date(b.time).getTime()
      );
    }

    // 构造含乱序、抖动、多任务、负值丢包与精确边界容差的确定性伪随机数据集
    let seed = 42;
    const rand = () => {
      seed = (seed * 1664525 + 1013904223) >>> 0;
      return seed / 0x100000000;
    };

    const baseTs = Date.parse("2026-06-01T00:00:00.000Z");
    const dataset = [];
    for (let step = 0; step < 80; step++) {
      const slotTs = baseTs + step * 5000;
      for (const taskId of [1, 2, 3, 4]) {
        const jitter = Math.floor(rand() * 900) - 450;
        const val = rand() < 0.1 ? -1 : Math.round(rand() * 200 * 10) / 10;
        dataset.push({
          time: new Date(slotTs + jitter).toISOString(),
          task_id: taskId,
          value: val,
        });
      }
    }
    // 打乱顺序验证预排序稳定性
    for (let i = dataset.length - 1; i > 0; i--) {
      const j = Math.floor(rand() * (i + 1));
      [dataset[i], dataset[j]] = [dataset[j], dataset[i]];
    }

    for (const toleranceMs of [0, 500, 1500, 3000]) {
      const expected = referenceCluster(dataset, toleranceMs);
      const actual = recordHelper.clusterPingRecords(dataset, toleranceMs);
      assert.deepEqual(actual, expected, `mismatch at toleranceMs=${toleranceMs}`);
    }
  });
});

// ============================================================================
// 5. rpc2.ts: 连接世代防撕裂、冷却期止风暴、StrictMode 兼容、快速失败零泄漏
// ============================================================================
describe("RPC2Client state machine", () => {
  const originalWebSocket = globalThis.WebSocket;
  const originalFetch = globalThis.fetch;
  const originalWindow = globalThis.window;

  let createdSockets = [];
  let fetchCalls = 0;

  class MockWebSocket {
    static CONNECTING = 0;
    static OPEN = 1;
    static CLOSING = 2;
    static CLOSED = 3;

    constructor(url) {
      this.url = url;
      this.readyState = MockWebSocket.CONNECTING;
      this.sent = [];
      this.closed = false;
      this.throwOnSend = false;
      this._listeners = new Map();
      createdSockets.push(this);
    }

    addEventListener(type, fn, opts) {
      if (!this._listeners.has(type)) this._listeners.set(type, new Set());
      const entry = { fn, once: Boolean(opts && opts.once) };
      this._listeners.get(type).add(entry);
    }

    removeEventListener(type, fn) {
      const set = this._listeners.get(type);
      if (!set) return;
      for (const entry of set) {
        if (entry.fn === fn) set.delete(entry);
      }
    }

    _dispatch(type, event) {
      const prop = this[`on${type}`];
      if (typeof prop === "function") {
        prop(event);
      }
      const set = this._listeners.get(type);
      if (!set) return;
      for (const entry of [...set]) {
        if (entry.once) set.delete(entry);
        entry.fn(event);
      }
    }

    send(payload) {
      if (this.throwOnSend) {
        throw new Error("socket write failure");
      }
      this.sent.push(payload);
    }

    close(code = 1000, reason = "") {
      if (this.readyState === MockWebSocket.CLOSED) return;
      this.closed = true;
      this.readyState = MockWebSocket.CLOSED;
      this._dispatch("close", { code, reason });
    }

    emitOpen() {
      this.readyState = MockWebSocket.OPEN;
      this._dispatch("open", {});
    }

    emitError(err = new Error("handshake failed")) {
      this._dispatch("error", err);
    }

    emitClose(code = 1006, reason = "abnormal") {
      this.readyState = MockWebSocket.CLOSED;
      this._dispatch("close", { code, reason });
    }
  }

  beforeEach(() => {
    createdSockets = [];
    fetchCalls = 0;
    globalThis.WebSocket = MockWebSocket;
    globalThis.window = {
      location: { protocol: "https:", host: "example.com" },
    };
    globalThis.fetch = async () => {
      fetchCalls++;
      return {
        ok: true,
        status: 200,
        statusText: "OK",
        json: async () => ({ jsonrpc: "2.0", result: { ok: true }, id: 1 }),
      };
    };
  });

  afterEach(() => {
    globalThis.WebSocket = originalWebSocket;
    globalThis.fetch = originalFetch;
    globalThis.window = originalWindow;
  });

  it("enters cooldown after maxReconnectAttempts so repeated call() does not trigger a reconnect storm", async () => {
    const client = new rpc2Module.RPC2Client("/api/rpc2", {
      autoConnect: false,
      autoReconnect: true,
      reconnectInterval: 10,
      maxReconnectAttempts: 1,
      enableHeartbeat: false,
    });

    const p1 = client.connect();
    assert.equal(createdSockets.length, 1);
    createdSockets[0].emitOpen();
    await p1;

    // 首次异常断开 -> 触发第 1 次重连（含最多 30% Jitter，等待 40ms）
    createdSockets[0].emitClose(1006, "drop");
    await new Promise((r) => setTimeout(r, 40));
    assert.equal(createdSockets.length, 2);

    // 第 1 次重连失败 -> 达到 maxReconnectAttempts=1，进入 60s 冷却期
    createdSockets[1].emitClose(1006, "still down");
    const socketsAfterExhaust = createdSockets.length;

    // 连续调用 5 次 call()，均应直接走 HTTP 回退，绝不再新建 WebSocket 制造重连风暴
    for (let i = 0; i < 5; i++) {
      const res = await client.call("common:getNodesLatestStatus");
      assert.deepEqual(res, { ok: true });
    }
    assert.equal(createdSockets.length, socketsAfterExhaust);
    assert.equal(fetchCalls, 5);

    client.disconnect();
  });

  it("recovers from ERROR state via reconnectIfNeeded(true) instead of staying permanently dead", async () => {
    const client = new rpc2Module.RPC2Client("/api/rpc2", {
      autoConnect: false,
      autoReconnect: false,
      enableHeartbeat: false,
    });

    const failedConnect = client.connect();
    createdSockets[0].emitError(new Error("403"));
    await assert.rejects(failedConnect);
    assert.equal(client.state, rpc2Types.RPC2ConnectionState.ERROR);

    // 显式恢复连接应成功离开 ERROR 态
    client.reconnectIfNeeded(true);
    assert.equal(createdSockets.length, 2);
    createdSockets[1].emitOpen();
    assert.equal(client.state, rpc2Types.RPC2ConnectionState.CONNECTED);

    client.disconnect();
  });

  it("disconnect() does not mutate autoReconnect (StrictMode safe) and rejects pending calls immediately on close", async () => {
    const client = new rpc2Module.RPC2Client("/api/rpc2", {
      autoConnect: false,
      autoReconnect: true,
      reconnectInterval: 20,
      maxReconnectAttempts: 3,
      requestTimeout: 30_000,
      enableHeartbeat: false,
    });

    const p1 = client.connect();
    createdSockets[0].emitOpen();
    await p1;

    // 发起一条在途 WS 请求，随后连接断开 -> 必须在远小于 30s 内立即 reject（不傻等 requestTimeout）
    const t0 = Date.now();
    const pendingWsCall = client.callViaWebSocket("common:getNodes");
    createdSockets[0].emitClose(1006, "reset");
    await assert.rejects(pendingWsCall);
    assert.ok(Date.now() - t0 < 500, "in-flight WS request should fail fast on socket close");
    assert.equal(client.pendingRequestCount, 0);

    // 模拟 StrictMode unmount -> remount
    client.disconnect();
    client.reconnectIfNeeded(true);
    const sockAfterRemount = createdSockets[createdSockets.length - 1];
    sockAfterRemount.emitOpen();
    assert.equal(client.state, rpc2Types.RPC2ConnectionState.CONNECTED);

    // 重连后若再次异常断开，autoReconnect 仍应生效
    const beforeDrop = createdSockets.length;
    sockAfterRemount.emitClose(1006, "drop after remount");
    await new Promise((r) => setTimeout(r, 80));
    assert.ok(
      createdSockets.length > beforeDrop,
      "autoReconnect must still work after disconnect + reconnectIfNeeded(true)"
    );

    client.disconnect();
  });

  it("cleans up pendingRequests when ws.send throws, falls back to HTTP via call(), and ignores stale zombie socket open events", async () => {
    const client = new rpc2Module.RPC2Client("/api/rpc2", {
      autoConnect: false,
      autoReconnect: false,
      enableHeartbeat: false,
    });

    const p1 = client.connect();
    const sock1 = createdSockets[0];
    sock1.emitOpen();
    await p1;

    // 1) callViaWebSocket 在 ws.send 抛错时应立刻 reject 且不残留 pendingRequests
    sock1.throwOnSend = true;
    await assert.rejects(client.callViaWebSocket("common:getVersion"), /socket write failure/);
    assert.equal(client.pendingRequestCount, 0);

    // 2) call() 在 ws.send 抛错时应立即回退到 HTTP 成功返回，且同样不残留 pendingRequests
    const fallbackRes = await client.call("common:getVersion");
    assert.deepEqual(fallbackRes, { ok: true });
    assert.equal(client.pendingRequestCount, 0);
    assert.equal(fetchCalls, 1);

    // 3) 模拟旧 socket 断开后迟到的 zombie onopen（不同世代），应被丢弃且绝不撕裂状态
    client.disconnect();
    sock1.readyState = MockWebSocket.CONNECTING;
    sock1.closed = false;
    sock1.emitOpen();
    assert.equal(client.state, rpc2Types.RPC2ConnectionState.DISCONNECTED);
    assert.notEqual(client.state, rpc2Types.RPC2ConnectionState.CONNECTED);
  });
});

// ============================================================================
// 6. securityHelper: 背景图 URL 校验与 Shell/PowerShell 命令转义
// ============================================================================
describe("securityHelper", () => {
  it("sanitizeBackgroundImageUrl allows safe URLs and blocks dangerous schemes and CSS escapes", () => {
    assert.equal(securityHelper.sanitizeBackgroundImageUrl(""), "");
    assert.equal(securityHelper.sanitizeBackgroundImageUrl("   "), "");
    assert.equal(securityHelper.sanitizeBackgroundImageUrl("/assets/bg.png"), "/assets/bg.png");
    assert.equal(
      securityHelper.sanitizeBackgroundImageUrl("https://cdn.example.com/bg.webp?v=1"),
      "https://cdn.example.com/bg.webp?v=1"
    );
    assert.equal(
      securityHelper.sanitizeBackgroundImageUrl("http://localhost:8080/bg.jpg"),
      "http://localhost:8080/bg.jpg"
    );

    const blocked = [
      "javascript:alert(1)",
      "JAVASCRIPT:alert(1)",
      "data:text/html,<script>alert(1)</script>",
      "vbscript:msgbox(1)",
      "//evil.example.com/bg.png",
      '/bg.png"); background: red; (',
      "https://example.com/a(b).png",
      "https://example.com/bg.png\ncolor:red",
      null,
      123,
    ];
    for (const url of blocked) {
      assert.equal(securityHelper.sanitizeBackgroundImageUrl(url), "", `should block: ${String(url)}`);
    }
  });

  it("quotePosixArg and quotePowerShellArg neutralize shell metacharacters", () => {
    const evil = "foo'bar; id && $(whoami) `uname`";
    assert.equal(
      securityHelper.quotePosixArg(evil),
      `'foo'\\''bar; id && $(whoami) \`uname\`'`
    );
    assert.equal(
      securityHelper.quotePowerShellArg(evil),
      `'foo''bar; id && $(whoami) \`uname\`'`
    );
  });
});

// ============================================================================
// 7. i18n 三语字典完整性与键一致性
// ============================================================================
describe("i18n locales integrity", () => {
  function flattenKeys(obj, prefix = "", out = new Map()) {
    for (const [k, v] of Object.entries(obj)) {
      const fullKey = prefix ? `${prefix}.${k}` : k;
      if (v && typeof v === "object" && !Array.isArray(v)) {
        flattenKeys(v, fullKey, out);
      } else {
        out.set(fullKey, v);
      }
    }
    return out;
  }

  it("en, zh_CN and zh_TW have 100% matching leaf key sets and no empty strings", () => {
    const localesDir = path.join(SRC_ROOT, "i18n", "locales");
    const en = flattenKeys(JSON.parse(fs.readFileSync(path.join(localesDir, "en.json"), "utf8")));
    const zhCN = flattenKeys(JSON.parse(fs.readFileSync(path.join(localesDir, "zh_CN.json"), "utf8")));
    const zhTW = flattenKeys(JSON.parse(fs.readFileSync(path.join(localesDir, "zh_TW.json"), "utf8")));

    const enKeys = [...en.keys()].sort();
    const zhCNKeys = [...zhCN.keys()].sort();
    const zhTWKeys = [...zhTW.keys()].sort();

    assert.deepEqual(zhCNKeys, enKeys, "zh_CN keys must match en keys");
    assert.deepEqual(zhTWKeys, enKeys, "zh_TW keys must match en keys");

    for (const [lang, map] of [
      ["en", en],
      ["zh_CN", zhCN],
      ["zh_TW", zhTW],
    ]) {
      for (const [key, val] of map.entries()) {
        assert.equal(typeof val, "string", `${lang}:${key} must be string`);
        assert.ok(val.trim().length > 0, `${lang}:${key} must not be empty`);
      }
    }

    // 关键新增键抽查
    for (const requiredKey of [
      "settings.database.title",
      "settings.database.maintenance_button",
      "account.2fa_code_label",
      "account.confirm_disable_2fa",
      "setup.title",
    ]) {
      assert.ok(en.has(requiredKey), `missing required i18n key: ${requiredKey}`);
    }
  });
});

// ============================================================================
// 8. 构建配置与依赖卫生回归检查
// ============================================================================
describe("build hygiene", () => {
  it("disables productionBrowserSourceMaps and removes circular komari-web dependency", () => {
    const pkg = JSON.parse(fs.readFileSync(path.join(FRONTEND_ROOT, "package.json"), "utf8"));
    assert.equal(pkg.dependencies?.["komari-web"], undefined);

    const lock = JSON.parse(fs.readFileSync(path.join(FRONTEND_ROOT, "package-lock.json"), "utf8"));
    assert.equal(lock.packages?.[""]?.dependencies?.["komari-web"], undefined);
    assert.equal(lock.packages?.["node_modules/komari-web"], undefined);

    assert.equal(
      fs.existsSync(path.join(FRONTEND_ROOT, "node_modules", "komari-web")),
      false,
      "node_modules/komari-web symlink must not exist"
    );

    const nextConfig = fs.readFileSync(path.join(FRONTEND_ROOT, "next.config.ts"), "utf8");
    assert.match(nextConfig, /productionBrowserSourceMaps:\s*false/);
  });
});
