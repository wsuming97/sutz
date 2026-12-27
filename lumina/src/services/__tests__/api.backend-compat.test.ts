import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const { rpcCallMock, MockRpcResponseError } = vi.hoisted(() => ({
  rpcCallMock: vi.fn(),
  MockRpcResponseError: class MockRpcResponseError extends Error {
    constructor(
      message: string,
      public readonly code?: number,
    ) {
      super(message);
    }
  },
}));

vi.mock("@/services/rpc2Client", () => ({
  getRpc2Client: () => ({ call: rpcCallMock }),
  RpcResponseError: MockRpcResponseError,
}));

import {
  getAdminClients,
  getLoadRecords,
  getNodes,
  getPingOverview,
  getPingRecords,
} from "@/services/api";

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

describe("server-monitor backend compatibility and security boundaries", () => {
  let warnSpy: ReturnType<typeof vi.spyOn>;

  beforeEach(() => {
    rpcCallMock.mockReset();
    warnSpy = vi.spyOn(console, "warn").mockImplementation(() => undefined);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    warnSpy.mockRestore();
  });

  it("strips agent token from getNodes (RPC and HTTP fallback) and getAdminClients", async () => {
    rpcCallMock.mockResolvedValueOnce({
      "node-1": {
        uuid: "node-1",
        name: "HK-1",
        token: "secret-agent-token",
        ipv4: "1.2.3.4",
      },
    });
    const rpcNodes = await getNodes();
    expect(rpcNodes).toHaveLength(1);
    expect("token" in rpcNodes[0]!).toBe(false);

    rpcCallMock.mockRejectedValueOnce(new Error("rpc unavailable"));
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValueOnce(
          jsonResponse({
            status: "success",
            data: [{ uuid: "node-2", name: "JP-1", token: "secret-2" }],
          }),
        )
        .mockResolvedValueOnce(
          jsonResponse([{ uuid: "node-2", name: "JP-1", token: "secret-3" }]),
        ),
    );
    const httpNodes = await getNodes();
    expect(httpNodes).toHaveLength(1);
    expect("token" in httpNodes[0]!).toBe(false);

    const adminClients = await getAdminClients();
    expect(adminClients).toHaveLength(1);
    expect("token" in adminClients[0]!).toBe(false);
  });

  it("normalizes fractional/out-of-range hours to integer and keeps 1h load resolution on common:getRecords", async () => {
    rpcCallMock.mockImplementation((method: string) => {
      if (method === "public:queryMetrics") {
        return Promise.reject(new MockRpcResponseError("method not found", -32601));
      }
      if (method === "common:getRecords") {
        return Promise.resolve({
          count: 0,
          records: {},
        });
      }
      return Promise.reject(new Error(`Unexpected RPC method: ${method}`));
    });

    const result = await getLoadRecords("node-1", 1.25);
    expect(result.records).toEqual([]);
    expect(result.count).toBe(0);
    expect(rpcCallMock).toHaveBeenCalledWith(
      "common:getRecords",
      expect.objectContaining({
        uuid: "node-1",
        hours: 2,
        type: "load",
        maxCount: 360,
      }),
      expect.anything(),
    );
  });

  it("handles Go nil slices (null) on /api/records/load and /api/records/ping HTTP fallbacks", async () => {
    rpcCallMock.mockRejectedValue(new Error("rpc down"));
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValueOnce(
          jsonResponse({ status: "success", data: { count: 0, records: null } }),
        )
        .mockResolvedValueOnce(
          jsonResponse({
            status: "success",
            data: { count: 0, records: null, tasks: null },
          }),
        ),
    );

    const loadRes = await getLoadRecords("node-1", 1, { skipMetricQuery: true });
    expect(loadRes.records).toEqual([]);
    expect(loadRes.count).toBe(0);

    const pingRes = await getPingRecords("node-1", 4);
    expect(pingRes.records).toEqual([]);
    expect(pingRes.tasks).toEqual([]);
    expect(pingRes.count).toBe(0);
  });

  it("marks taskAssignmentsKnown=true on common:getRecords ping overview when clients is explicitly provided (including empty/null)", async () => {
    rpcCallMock.mockImplementation((method: string) => {
      if (method === "public:queryMetrics") {
        return Promise.reject(new MockRpcResponseError("method not found", -32601));
      }
      if (method === "common:getRecords") {
        return Promise.resolve({
          count: 0,
          records: [],
          tasks: [{ id: 5, name: "联通", interval: 60, clients: null }],
        });
      }
      return Promise.reject(new Error(`Unexpected RPC method: ${method}`));
    });

    const overview = await getPingOverview(1, 5);
    expect(overview.records).toEqual([]);
    expect(overview.tasks).toEqual([
      expect.objectContaining({ id: 5, name: "联通", clients: [] }),
    ]);
    expect(overview.taskAssignmentsKnown).toBe(true);
  });
});
