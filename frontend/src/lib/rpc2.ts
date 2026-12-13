import type {
  JSONRPC2Request,
  JSONRPC2Response,
  JSONRPC2BatchRequest,
  JSONRPC2BatchResponse,
  RPC2ConnectionStateType,
  RPC2ConnectionOptions,
  RPC2CallOptions,
  RPC2EventListeners,
} from "../types/rpc2";
import { RPC2ConnectionState } from "../types/rpc2";

const MAX_RECONNECT_BACKOFF_MS = 30_000;
const COOLDOWN_RETRY_INTERVAL_MS = 60_000;
const CONNECT_TIMEOUT_MS = 10_000;

/**
 * RPC2 客户端类
 * 支持通过 WebSocket 和 HTTP POST 调用 JSON-RPC 2.0 接口
 */
export class RPC2Client {
  private ws: WebSocket | null = null;
  private connectionState: RPC2ConnectionStateType = RPC2ConnectionState.DISCONNECTED;
  private connectionGen = 0;
  private manualDisconnect = false;
  private nextCooldownRetryAt = 0;
  private requestId = 0;
  private pendingRequests = new Map<
    string | number,
    {
      resolve: (value: any) => void;
      reject: (reason?: any) => void;
      timeout?: ReturnType<typeof setTimeout>;
    }
  >();
  private reconnectAttempts = 0;
  private reconnectTimeout?: ReturnType<typeof setTimeout>;
  private connectTimeout?: ReturnType<typeof setTimeout>;
  private heartbeatInterval?: ReturnType<typeof setInterval>;
  private eventListeners: RPC2EventListeners = {};

  private readonly baseUrl: string;
  private readonly options: Required<RPC2ConnectionOptions>;

  constructor(baseUrl = "/api/rpc2", options: RPC2ConnectionOptions = {}) {
    this.baseUrl = baseUrl;
    this.options = {
      autoConnect: true,
      autoReconnect: true,
      reconnectInterval: 3000,
      maxReconnectAttempts: 5,
      requestTimeout: 30000,
      enableHeartbeat: true,
      heartbeatInterval: 15000,
      headers: {
        "Content-Type": "application/json",
      },
      ...options,
    };

    if (this.options.autoConnect) {
      this.autoConnect();
    }
  }

  /**
   * 获取当前连接状态
   */
  get state(): RPC2ConnectionStateType {
    return this.connectionState;
  }

  /**
   * 获取当前在途请求数量（便于监控与测试断言无泄漏）
   */
  get pendingRequestCount(): number {
    return this.pendingRequests.size;
  }

  /**
   * 设置事件监听器
   */
  setEventListeners(listeners: RPC2EventListeners): void {
    this.eventListeners = { ...this.eventListeners, ...listeners };
  }

  /**
   * 建立 WebSocket 连接
   */
  async connect(): Promise<void> {
    if (
      this.connectionState === RPC2ConnectionState.CONNECTED ||
      this.connectionState === RPC2ConnectionState.CONNECTING
    ) {
      return;
    }

    this.manualDisconnect = false;
    if (this.reconnectTimeout) {
      clearTimeout(this.reconnectTimeout);
      this.reconnectTimeout = undefined;
    }
    if (this.connectTimeout) {
      clearTimeout(this.connectTimeout);
      this.connectTimeout = undefined;
    }

    // 清理可能残留的旧连接，避免僵尸 socket 覆写状态
    this.disposeSocket(this.ws);
    this.ws = null;

    const gen = ++this.connectionGen;
    this.setConnectionState(RPC2ConnectionState.CONNECTING);

    try {
      const wsUrl = this.getWebSocketUrl();
      const ws = new WebSocket(wsUrl);
      this.ws = ws;
      this.setupWebSocketHandlers(ws, gen);

      await new Promise<void>((resolve, reject) => {
        const handleOpen = () => {
          cleanup();
          resolve();
        };
        const handleError = () => {
          cleanup();
          reject(new Error("WebSocket 连接失败"));
        };
        const handleClose = () => {
          cleanup();
          reject(new Error("WebSocket 连接关闭"));
        };
        const timeout = setTimeout(() => {
          cleanup();
          if (gen === this.connectionGen && this.ws === ws) {
            this.disposeSocket(ws);
            this.ws = null;
          } else {
            this.disposeSocket(ws);
          }
          reject(new Error("WebSocket 连接超时"));
        }, CONNECT_TIMEOUT_MS);
        this.connectTimeout = timeout;

        const cleanup = () => {
          clearTimeout(timeout);
          if (this.connectTimeout === timeout) {
            this.connectTimeout = undefined;
          }
          ws.removeEventListener("open", handleOpen);
          ws.removeEventListener("error", handleError);
          ws.removeEventListener("close", handleClose);
        };

        ws.addEventListener("open", handleOpen, { once: true });
        ws.addEventListener("error", handleError, { once: true });
        ws.addEventListener("close", handleClose, { once: true });
      });
    } catch (error) {
      if (gen === this.connectionGen) {
        this.stopHeartbeat();
        this.setConnectionState(RPC2ConnectionState.ERROR);
        this.eventListeners.onError?.(error as Error);
        this.scheduleReconnectIfAllowed();
      }
      throw error;
    }
  }

  /**
   * 外部恢复事件（如网络 online、页签可见或 Provider 重新挂载）触发温和重连。
   * 当 force=true（如 StrictMode 重新挂载）时，允许清除 manualDisconnect 并尝试恢复连接。
   */
  reconnectIfNeeded(force = false): void {
    if (typeof window === "undefined") {
      return;
    }
    if (!force && (this.manualDisconnect || !this.options.autoConnect)) {
      return;
    }
    if (force) {
      this.manualDisconnect = false;
    }
    if (
      this.connectionState === RPC2ConnectionState.DISCONNECTED ||
      this.connectionState === RPC2ConnectionState.ERROR
    ) {
      this.reconnectAttempts = 0;
      this.nextCooldownRetryAt = 0;
      this.autoConnect();
    }
  }

  /**
   * 自动建立连接（非阻塞）
   */
  private autoConnect(): void {
    if (typeof window === "undefined") {
      return;
    }
    if (this.manualDisconnect) {
      return;
    }
    if (
      this.connectionState !== RPC2ConnectionState.DISCONNECTED &&
      this.connectionState !== RPC2ConnectionState.ERROR
    ) {
      return;
    }

    this.connect().catch((error) => {
      console.warn("自动连接失败:", error?.message ?? error);
    });
  }

  /**
   * 断开 WebSocket 连接（不篡改 this.options.autoReconnect，兼容 StrictMode 重挂载）
   */
  disconnect(): void {
    this.manualDisconnect = true;
    this.connectionGen++;

    if (this.reconnectTimeout) {
      clearTimeout(this.reconnectTimeout);
      this.reconnectTimeout = undefined;
    }
    if (this.connectTimeout) {
      clearTimeout(this.connectTimeout);
      this.connectTimeout = undefined;
    }

    this.stopHeartbeat();
    this.disposeSocket(this.ws);
    this.ws = null;

    this.setConnectionState(RPC2ConnectionState.DISCONNECTED);
    this.clearPendingRequests(new Error("连接已断开"));
  }

  /**
   * 通过 WebSocket 调用 RPC 方法
   */
  async callViaWebSocket<TParams = any, TResult = any>(
    method: string,
    params?: TParams,
    options: RPC2CallOptions = {}
  ): Promise<TResult> {
    if (this.connectionState !== RPC2ConnectionState.CONNECTED) {
      throw new Error("WebSocket 未连接");
    }

    const request: JSONRPC2Request<TParams> = {
      jsonrpc: "2.0",
      method,
      params,
      id: options.notification ? undefined : this.generateRequestId(),
    };

    if (options.notification) {
      this.sendMessage(request);
      return undefined as TResult;
    }

    return new Promise<TResult>((resolve, reject) => {
      const id = request.id!;
      const timeout = setTimeout(() => {
        this.pendingRequests.delete(id);
        reject(new Error(`请求超时: ${method}`));
      }, options.timeout || this.options.requestTimeout);

      this.pendingRequests.set(id, {
        resolve,
        reject,
        timeout,
      });

      try {
        this.sendMessage(request);
      } catch (err) {
        clearTimeout(timeout);
        this.pendingRequests.delete(id);
        reject(err);
      }
    });
  }

  /**
   * 通过 HTTP POST 调用 RPC 方法
   */
  async callViaHTTP<TParams = any, TResult = any>(
    method: string,
    params?: TParams,
    options: RPC2CallOptions = {}
  ): Promise<TResult> {
    const request: JSONRPC2Request<TParams> = {
      jsonrpc: "2.0",
      method,
      params,
      id: options.notification ? undefined : this.generateRequestId(),
    };

    try {
      const response = await fetch(this.baseUrl, {
        method: "POST",
        headers: this.options.headers,
        body: JSON.stringify(request),
        signal: options.timeout ? AbortSignal.timeout(options.timeout) : undefined,
      });

      if (!response.ok) {
        throw new Error(`HTTP ${response.status}: ${response.statusText}`);
      }

      if (options.notification) {
        return undefined as TResult;
      }

      const jsonResponse: JSONRPC2Response<TResult> = await response.json();

      if ("error" in jsonResponse) {
        throw new Error(`RPC Error ${jsonResponse.error.code}: ${jsonResponse.error.message}`);
      }

      return jsonResponse.result;
    } catch (error) {
      if (error instanceof Error) {
        throw error;
      }
      throw new Error(`请求失败: ${method}`);
    }
  }

  /**
   * 批量调用（仅支持 HTTP）
   */
  async batchCall(
    requests: Array<{
      method: string;
      params?: any;
      notification?: boolean;
    }>
  ): Promise<any[]> {
    const batchRequest: JSONRPC2BatchRequest = requests.map((req) => ({
      jsonrpc: "2.0",
      method: req.method,
      params: req.params,
      id: req.notification ? undefined : this.generateRequestId(),
    }));

    try {
      const response = await fetch(this.baseUrl, {
        method: "POST",
        headers: this.options.headers,
        body: JSON.stringify(batchRequest),
      });

      if (!response.ok) {
        throw new Error(`HTTP ${response.status}: ${response.statusText}`);
      }

      const jsonResponse: JSONRPC2BatchResponse = await response.json();

      return jsonResponse.map((res) => {
        if ("error" in res) {
          throw new Error(`RPC Error ${res.error.code}: ${res.error.message}`);
        }
        return res.result;
      });
    } catch (error) {
      if (error instanceof Error) {
        throw error;
      }
      throw new Error("批量请求失败");
    }
  }

  /**
   * 自动选择调用方式（优先使用 WebSocket；受冷却期约束，不绕过重连上限形成 2s 风暴）
   */
  async call<TParams = any, TResult = any>(
    method: string,
    params?: TParams,
    options: RPC2CallOptions = {}
  ): Promise<TResult> {
    if (
      this.options.autoConnect &&
      !this.manualDisconnect &&
      (this.connectionState === RPC2ConnectionState.DISCONNECTED ||
        this.connectionState === RPC2ConnectionState.ERROR) &&
      Date.now() >= this.nextCooldownRetryAt
    ) {
      // 冷却期到达后允许做一次低频恢复探测，避免 ERROR 态永久假死且杜绝 2s 重连风暴
      this.nextCooldownRetryAt = Date.now() + COOLDOWN_RETRY_INTERVAL_MS;
      this.reconnectAttempts = 0;
      this.autoConnect();
    }

    if (this.connectionState === RPC2ConnectionState.CONNECTED) {
      try {
        return await this.callViaWebSocket(method, params, options);
      } catch {
        return await this.callViaHTTP(method, params, options);
      }
    }

    return this.callViaHTTP(method, params, options);
  }

  private getWebSocketUrl(): string {
    if (typeof window === "undefined") {
      throw new Error("WebSocket connections are not available during server-side rendering");
    }
    const protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
    const host = window.location.host;
    return `${protocol}//${host}${this.baseUrl}`;
  }

  private disposeSocket(ws: WebSocket | null): void {
    if (!ws) return;
    try {
      ws.onopen = null;
      ws.onmessage = null;
      ws.onclose = null;
      ws.onerror = null;
      if (ws.readyState === WebSocket.CONNECTING || ws.readyState === WebSocket.OPEN) {
        ws.close();
      }
    } catch {
      // ignore socket close errors during disposal
    }
  }

  private setupWebSocketHandlers(ws: WebSocket, gen: number): void {
    ws.onopen = () => {
      if (gen !== this.connectionGen || this.ws !== ws) {
        this.disposeSocket(ws);
        return;
      }
      this.setConnectionState(RPC2ConnectionState.CONNECTED);
      this.reconnectAttempts = 0;
      this.nextCooldownRetryAt = 0;
      this.startHeartbeat();
      this.eventListeners.onConnect?.();
    };

    ws.onmessage = (event) => {
      if (gen !== this.connectionGen || this.ws !== ws) return;
      try {
        const data = JSON.parse(event.data);
        this.handleMessage(data);
        this.eventListeners.onMessage?.(data);
      } catch (error) {
        console.error("解析 WebSocket 消息失败:", error);
      }
    };

    ws.onclose = () => {
      if (gen !== this.connectionGen || this.ws !== ws) return;
      this.ws = null;
      this.stopHeartbeat();
      this.setConnectionState(RPC2ConnectionState.DISCONNECTED);
      // 立即释放所有在途请求，使其无需空等 30s 超时即可回退 HTTP
      this.clearPendingRequests(new Error("WebSocket 连接已断开"));
      this.eventListeners.onDisconnect?.();

      this.scheduleReconnectIfAllowed();
    };

    ws.onerror = () => {
      if (gen !== this.connectionGen || this.ws !== ws) return;
      console.warn("WebSocket 连接错误，RPC2 将使用 HTTP 回退。");
      this.eventListeners.onError?.(new Error("WebSocket 连接错误"));
    };
  }

  private scheduleReconnectIfAllowed(): void {
    if (this.manualDisconnect || !this.options.autoReconnect) {
      return;
    }
    if (this.reconnectTimeout) {
      return;
    }
    if (this.reconnectAttempts < this.options.maxReconnectAttempts) {
      this.attemptReconnect();
    } else {
      // 重试上限耗尽后进入冷却期，阻止 call() 每 2s 重复拉起 WS 握手
      this.nextCooldownRetryAt = Date.now() + COOLDOWN_RETRY_INTERVAL_MS;
    }
  }

  private handleMessage(data: JSONRPC2Response): void {
    if (!data.id) return;

    const pending = this.pendingRequests.get(data.id);
    if (!pending) return;

    this.pendingRequests.delete(data.id);

    if (pending.timeout) {
      clearTimeout(pending.timeout);
    }

    if ("error" in data) {
      pending.reject(new Error(`RPC Error ${data.error.code}: ${data.error.message}`));
    } else {
      pending.resolve(data.result);
    }
  }

  private sendMessage(message: JSONRPC2Request): void {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
      throw new Error("WebSocket 未连接");
    }

    this.ws.send(JSON.stringify(message));
  }

  private setConnectionState(state: RPC2ConnectionStateType): void {
    this.connectionState = state;
  }

  private generateRequestId(): number {
    return ++this.requestId;
  }

  private clearPendingRequests(error: Error): void {
    for (const [, pending] of this.pendingRequests) {
      if (pending.timeout) {
        clearTimeout(pending.timeout);
      }
      pending.reject(error);
    }
    this.pendingRequests.clear();
  }

  private startHeartbeat(): void {
    if (!this.options.enableHeartbeat) {
      return;
    }

    this.stopHeartbeat();

    this.heartbeatInterval = setInterval(() => {
      if (typeof document !== "undefined" && document.hidden) {
        return;
      }
      if (this.ws && this.ws.readyState === WebSocket.OPEN) {
        try {
          const heartbeatRequest: JSONRPC2Request = {
            jsonrpc: "2.0",
            method: "rpc.ping",
            params: { timestamp: Date.now() },
          };
          this.ws.send(JSON.stringify(heartbeatRequest));
        } catch (error) {
          console.warn("发送心跳包失败:", error);
        }
      }
    }, this.options.heartbeatInterval);
  }

  private stopHeartbeat(): void {
    if (this.heartbeatInterval) {
      clearInterval(this.heartbeatInterval);
      this.heartbeatInterval = undefined;
    }
  }

  private attemptReconnect(): void {
    this.reconnectAttempts++;
    this.setConnectionState(RPC2ConnectionState.RECONNECTING);
    this.eventListeners.onReconnecting?.(this.reconnectAttempts);

    // 指数退避 + 0~20% 随机抖动，防止服务端恢复时同步重连风暴
    const baseDelay = Math.min(
      MAX_RECONNECT_BACKOFF_MS,
      this.options.reconnectInterval * Math.pow(2, this.reconnectAttempts - 1)
    );
    const jitter = Math.floor(baseDelay * 0.2 * Math.random());
    const delay = baseDelay + jitter;

    this.reconnectTimeout = setTimeout(() => {
      this.reconnectTimeout = undefined;
      if (this.manualDisconnect) return;
      this.connect().catch(() => {
        // 失败由 connect() 的 catch 统一调度下一次退避或进入冷却
      });
    }, delay);
  }
}
