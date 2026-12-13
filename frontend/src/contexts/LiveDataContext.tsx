"use client";

import React, {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import type { LiveDataResponse, Record as NodeRecord } from "../types/LiveData";
import { useRPC2Call } from "./RPC2Context";
import { usePublicInfo } from "./PublicInfoContext";
import { useSpaPathname } from "@/hooks/useSpaPathname";

// 外部轻量原子化 Store：支持按 uuid 切片订阅，避免单节点数据变化触发整树重渲染
type Listener = () => void;

class LiveDataStore {
  private snapshot: LiveDataResponse | null = null;
  private onlineSet: Set<string> = new Set();
  private listeners = new Set<Listener>();
  private nodeListeners = new Map<string, Set<Listener>>();

  getSnapshot = (): LiveDataResponse | null => this.snapshot;
  getOnlineSet = (): Set<string> => this.onlineSet;

  getNodeRecord = (uuid: string): NodeRecord | undefined => {
    return this.snapshot?.data?.data?.[uuid];
  };

  getNodeOnline = (uuid: string): boolean => {
    return this.onlineSet.has(uuid);
  };

  subscribe = (listener: Listener): (() => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

  subscribeNode = (uuid: string, listener: Listener): (() => void) => {
    let set = this.nodeListeners.get(uuid);
    if (!set) {
      set = new Set();
      this.nodeListeners.set(uuid, set);
    }
    set.add(listener);
    return () => {
      const current = this.nodeListeners.get(uuid);
      if (current) {
        current.delete(listener);
        if (current.size === 0) {
          this.nodeListeners.delete(uuid);
        }
      }
    };
  };

  setSnapshot(next: LiveDataResponse) {
    const prevData = this.snapshot?.data?.data;
    const prevOnline = this.onlineSet;
    const nextOnline = new Set<string>(next.data.online);

    this.snapshot = next;
    this.onlineSet = nextOnline;

    this.listeners.forEach((fn) => fn());

    // 仅通知状态或更新时间发生变化的节点订阅者
    this.nodeListeners.forEach((listeners, uuid) => {
      const prevRec = prevData?.[uuid];
      const nextRec = next.data.data[uuid];
      const onlineChanged = prevOnline.has(uuid) !== nextOnline.has(uuid);
      const recordChanged =
        prevRec?.updated_at !== nextRec?.updated_at ||
        prevRec?.cpu?.usage !== nextRec?.cpu?.usage ||
        prevRec?.ram?.used !== nextRec?.ram?.used ||
        prevRec?.network?.up !== nextRec?.network?.up ||
        prevRec?.network?.down !== nextRec?.network?.down;
      if (onlineChanged || recordChanged) {
        listeners.forEach((fn) => fn());
      }
    });
  }
}

export const liveDataStore = new LiveDataStore();

/**
 * 按单个节点 uuid 切片订阅实时数据（仅该节点指标或在线状态变化时触发重渲染）。
 */
export function useNodeLiveData(uuid: string): {
  live: NodeRecord | undefined;
  online: boolean;
} {
  const subscribe = useCallback(
    (cb: () => void) => liveDataStore.subscribeNode(uuid, cb),
    [uuid]
  );
  const live = useSyncExternalStore(
    subscribe,
    () => liveDataStore.getNodeRecord(uuid),
    () => undefined
  );
  const online = useSyncExternalStore(
    subscribe,
    () => liveDataStore.getNodeOnline(uuid),
    () => false
  );
  return { live, online };
}

/**
 * 订阅在线节点 Set（O(1) 查找）。
 */
export function useLiveDataOnlineSet(): Set<string> {
  return useSyncExternalStore(
    liveDataStore.subscribe,
    liveDataStore.getOnlineSet,
    () => EMPTY_ONLINE_SET
  );
}

const EMPTY_ONLINE_SET = new Set<string>();

interface LiveDataContextType {
  live_data: LiveDataResponse | null;
  showCallout: boolean;
  onRefresh: (callback: (data: LiveDataResponse) => void) => () => void;
}

const LiveDataContext = createContext<LiveDataContextType>({
  live_data: null,
  showCallout: true,
  onRefresh: () => () => {},
});

export const LiveDataProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const live_data = useSyncExternalStore(
    liveDataStore.subscribe,
    liveDataStore.getSnapshot,
    () => null
  );
  const [showCallout, setShowCallout] = useState(true);
  const refreshCallbacksRef = useRef<Set<(data: LiveDataResponse) => void>>(new Set());
  const { call } = useRPC2Call();
  const { publicInfo } = usePublicInfo();
  const pathname = useSpaPathname();

  // 在 /admin 管理后台与首次部署 need_setup 期间暂停前台 2s 轮询
  const isPollingPausedByRoute =
    pathname.startsWith("/admin") || Boolean(publicInfo?.need_setup);

  const onRefresh = useCallback((callback: (data: LiveDataResponse) => void) => {
    refreshCallbacksRef.current.add(callback);
    return () => {
      refreshCallbacksRef.current.delete(callback);
    };
  }, []);

  const notifyRefreshCallbacks = useCallback((data: LiveDataResponse) => {
    refreshCallbacksRef.current.forEach((callback) => callback(data));
  }, []);

  useEffect(() => {
    if (typeof window === "undefined" || isPollingPausedByRoute) return;

    let timer: number | undefined;
    let stopped = false;
    let running = false;
    const intervalMs = 2000;

    const scheduleNext = () => {
      if (stopped || document.hidden) return;
      if (timer) window.clearTimeout(timer);
      timer = window.setTimeout(fetchLatest, intervalMs);
    };

    const fetchLatest = async () => {
      if (stopped || running || document.hidden) return;
      running = true;
      try {
        const result: Record<string, any> = await call("common:getNodesLatestStatus");
        if (stopped) return;

        const online = Object.values(result)
          .filter((v: any) => v?.online)
          .map((v: any) => v.client as string);

        const dataMap: Record<string, any> = {};
        for (const [uuid, v] of Object.entries(result)) {
          const rec = v as any;
          dataMap[uuid] = {
            cpu: { usage: typeof rec.cpu === "number" ? rec.cpu : 0 },
            ram: { used: rec.ram ?? 0 },
            swap: { used: rec.swap ?? 0 },
            load: {
              load1: rec.load ?? 0,
              load5: rec.load5 ?? 0,
              load15: rec.load15 ?? 0,
            },
            disk: { used: rec.disk ?? 0 },
            network: {
              up: rec.net_out ?? 0,
              down: rec.net_in ?? 0,
              totalUp: rec.net_total_out ?? rec.net_total_up ?? 0,
              totalDown: rec.net_total_in ?? rec.net_total_down ?? 0,
            },
            connections: {
              tcp: rec.connections ?? 0,
              udp: rec.connections_udp ?? 0,
            },
            gpu:
              rec.gpu !== undefined
                ? { count: 0, average_usage: rec.gpu, detailed_info: [] }
                : undefined,
            uptime: rec.uptime ?? 0,
            process: rec.process ?? 0,
            message: "",
            updated_at: rec.time ?? 0,
          };
        }

        const live: LiveDataResponse = {
          data: {
            online,
            data: dataMap,
          },
          status: "ok",
        };
        liveDataStore.setSnapshot(live);
        setShowCallout(true);
        notifyRefreshCallbacks(live);
      } catch (e) {
        if (stopped) return;
        console.error("RPC2 获取最新状态失败:", e);
        setShowCallout(false);
      } finally {
        running = false;
        scheduleNext();
      }
    };

    const handleVisibilityChange = () => {
      if (document.hidden) {
        if (timer) {
          window.clearTimeout(timer);
          timer = undefined;
        }
      } else {
        void fetchLatest();
      }
    };

    document.addEventListener("visibilitychange", handleVisibilityChange);
    if (!document.hidden) {
      void fetchLatest();
    }

    return () => {
      stopped = true;
      document.removeEventListener("visibilitychange", handleVisibilityChange);
      if (timer) window.clearTimeout(timer);
    };
  }, [call, notifyRefreshCallbacks, isPollingPausedByRoute]);

  const contextValue = useMemo(
    () => ({ live_data, showCallout, onRefresh }),
    [live_data, showCallout, onRefresh]
  );

  return (
    <LiveDataContext.Provider value={contextValue}>
      {children}
    </LiveDataContext.Provider>
  );
};

export const useLiveData = () => useContext(LiveDataContext);

export default LiveDataContext;
