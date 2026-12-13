import { useEffect, useState } from 'react';
import { useRPC2Call } from '@/contexts/RPC2Context';
import { fetchPingRecords, PING_RECORDS_AUTO_REFRESH_MS, type PingRecord } from '@/lib/pingRecords';

export interface PingHistoryPoint {
  time: string;
  latency: number | null;
  loss: number | null;
}

export interface PingStats {
  avgLatency: number;
  avgLoss: number;
  avgVolatility: number;
  history: PingHistoryPoint[];
  hasData: boolean;
  isLoaded: boolean;
  isLoading: boolean;
}

const HISTORY_BUCKET_COUNT = 28;

function createEmptyStats({
  isLoaded = false,
  isLoading = false,
}: { isLoaded?: boolean; isLoading?: boolean } = {}): PingStats {
  return {
    avgLatency: 0,
    avgLoss: 0,
    avgVolatility: 0,
    history: [],
    hasData: false,
    isLoaded,
    isLoading,
  };
}

function buildPingHistory(records: PingRecord[]): PingHistoryPoint[] {
  if (!records || records.length === 0) {
    return [];
  }

  let firstTime = Infinity;
  let lastTime = -Infinity;
  const parsed: Array<{ ts: number; value: number }> = [];

  for (let i = 0; i < records.length; i++) {
    const ts = Date.parse(records[i].time);
    if (!Number.isFinite(ts)) continue;
    if (ts < firstTime) firstTime = ts;
    if (ts > lastTime) lastTime = ts;
    parsed.push({ ts, value: records[i].value });
  }

  if (parsed.length === 0) {
    return [];
  }

  const bucketCount = Math.min(HISTORY_BUCKET_COUNT, parsed.length);
  const bucketSize = Math.max(1, (lastTime - firstTime) / bucketCount);
  const sumLat = new Float64Array(bucketCount);
  const cntValid = new Int32Array(bucketCount);
  const cntTotal = new Int32Array(bucketCount);

  // 单趟 O(N) 线性分桶，替代 28 次全量 filter O(28N)
  for (let i = 0; i < parsed.length; i++) {
    const { ts, value } = parsed[i];
    const idx = Math.min(bucketCount - 1, Math.max(0, Math.floor((ts - firstTime) / bucketSize)));
    cntTotal[idx]++;
    if (value >= 0) {
      sumLat[idx] += value;
      cntValid[idx]++;
    }
  }

  const result: PingHistoryPoint[] = new Array(bucketCount);
  for (let i = 0; i < bucketCount; i++) {
    const total = cntTotal[i];
    const valid = cntValid[i];
    result[i] = {
      time: new Date(firstTime + bucketSize * i).toISOString(),
      latency: valid > 0 ? sumLat[i] / valid : null,
      loss: total > 0 ? ((total - valid) / total) * 100 : null,
    };
  }
  return result;
}

export function usePingStats(uuid: string, hours: number = 24, enabled: boolean = true): PingStats {
  const { call } = useRPC2Call();
  const [stats, setStats] = useState<PingStats>(() => createEmptyStats());

  useEffect(() => {
    if (!enabled) {
      return;
    }

    if (!uuid.trim()) {
      setStats(createEmptyStats({ isLoaded: true }));
      return;
    }

    let active = true;

    let hasReceivedResponse = false;

    const fetchStats = async (forceRefresh = false) => {
      try {
        if (!hasReceivedResponse) {
          setStats((previous) => ({ ...previous, isLoading: true }));
        }

        const result = await fetchPingRecords(call, uuid, hours, { forceRefresh });
        if (!active) return;

        hasReceivedResponse = true;
        const records = result?.records || [];
        const tasks = result?.tasks || [];

        if (records.length === 0 || tasks.length === 0) {
          setStats(createEmptyStats({ isLoaded: true }));
          return;
        }

        const history = buildPingHistory(records);
        const latencyValues = tasks
          .map((task) => task.avg ?? task.latest ?? task.value ?? task.p50)
          .filter((value): value is number => typeof value === 'number' && Number.isFinite(value));
        const avgLatency = latencyValues.length > 0
          ? latencyValues.reduce((sum, value) => sum + value, 0) / latencyValues.length
          : 0;

        // Calculate average loss from tasks
        const totalLoss = tasks.reduce((sum, task) => sum + (task.loss || 0), 0);
        const avgLoss = tasks.length > 0 ? totalLoss / tasks.length : 0;

        // Calculate volatility (p99/p50 ratio average)
        const volatilityValues = tasks
          .filter(task => task.p99_p50_ratio !== undefined && task.p99_p50_ratio > 0)
          .map(task => task.p99_p50_ratio!);

        const avgVolatility = volatilityValues.length > 0
          ? volatilityValues.reduce((sum, val) => sum + val, 0) / volatilityValues.length
          : 0;

        setStats({
          avgLatency,
          avgLoss,
          avgVolatility,
          history,
          hasData: true,
          isLoaded: true,
          isLoading: false,
        });
      } catch {
        if (!active) return;
        if (!hasReceivedResponse) {
          setStats(createEmptyStats({ isLoaded: true }));
        }
      }
    };

    void fetchStats();
    const refreshTimer = window.setInterval(() => {
      if (typeof document !== "undefined" && document.hidden) return;
      void fetchStats(true);
    }, PING_RECORDS_AUTO_REFRESH_MS);

    return () => {
      active = false;
      window.clearInterval(refreshTimer);
    };
  }, [uuid, hours, enabled, call]);

  return stats;
}
