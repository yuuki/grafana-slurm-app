import { JobPhasesAnalysis } from './collect';
import {
  buildBasis,
  buildCoverageNotes,
  buildLimitNotes,
  buildMarkerLanes,
  buildTimelineMarks,
  describeIdleRun,
  describeMixedMark,
  describeNotComputed,
  describeWindow,
  draftLabel,
  formatByteRate,
  formatCpu,
  formatNumber,
  formatSeconds,
  formatShares,
  idleNowWithoutStall,
  orderedTotals,
  phaseBackground,
  PHASE_LABELS,
  REASON_TEXT,
  stalledNowSeconds,
  TimelineMark,
} from './present';
import { segmentPhases } from './segment';
import { IdleRunInfo, PHASE_ORDER, PhaseId, PhaseSegment, PhaseTotal, UNCLASSIFIED_REASONS } from './types';

function total(phase: PhaseId, share: number): PhaseTotal {
  return {
    phase,
    seconds: share * 100_000,
    share,
    segmentCount: 1,
    evidence: { gpuPowerWatts: null, gpuUtilPercent: null, cpuBusy: null, storageWriteBytesPerSecond: null, networkBytesPerSecond: null },
  };
}

function printed(shares: Map<PhaseId, string>): number {
  return [...shares.values()].reduce((sum, text) => sum + (text.startsWith('<') ? 0 : Math.round(parseFloat(text) * 10)), 0);
}

describe('formatShares', () => {
  it('prints shares with one decimal that add up to exactly 100.0', () => {
    const shares = formatShares([total('init', 1 / 3), total('compute', 1 / 3), total('stalled', 1 / 3)]);
    expect([...shares.values()]).toEqual(['33.4%', '33.3%', '33.3%']);
    expect(printed(shares)).toBe(1000);
  });

  it('adds up for the example of the issue', () => {
    const shares = formatShares([total('init', 0.05), total('compute', 0.81), total('checkpoint', 0.12), total('stalled', 0.02)]);
    expect([...shares.entries()]).toEqual([
      ['init', '5.0%'],
      ['compute', '81.0%'],
      ['checkpoint', '12.0%'],
      ['stalled', '2.0%'],
    ]);
  });

  it('adds up for random splits, each share within 0.1 of its exact value', () => {
    let state = 42;
    const random = () => {
      state = (state * 1103515245 + 12345) % 2147483648;
      return state / 2147483648;
    };
    for (let round = 0; round < 500; round++) {
      const weights = PHASE_ORDER.map(() => (random() < 0.2 ? 0 : random() ** 3)).map((weight, index) => (index === 1 ? weight + 0.01 : weight));
      const sum = weights.reduce((a, b) => a + b, 0);
      const totals = PHASE_ORDER.map((phase, index) => total(phase, weights[index] / sum)).filter((item) => item.share > 0);
      const shares = formatShares(totals);
      const tiny = [...shares.values()].filter((text) => text.startsWith('<')).length;
      // A share printed as "<0.1%" stands for less than 0.1; the rest then adds up to 100.0 minus at most that.
      expect(printed(shares)).toBeLessThanOrEqual(1000);
      expect(printed(shares)).toBeGreaterThanOrEqual(1000 - tiny);
      for (const item of totals) {
        const text = shares.get(item.phase)!;
        if (!text.startsWith('<')) {
          expect(Math.abs(parseFloat(text) - item.share * 100)).toBeLessThan(0.1 + 1e-9);
        } else {
          expect(item.share * 100).toBeLessThan(0.1);
        }
      }
    }
  });

  it('never prints a phase that exists as 0.0%', () => {
    const shares = formatShares([total('compute', 0.9996), total('checkpoint', 0.0004)]);
    expect(shares.get('checkpoint')).toBe('<0.1%');
    expect(shares.get('compute')).toBe('100.0%');
  });

  it('returns nothing for no totals', () => {
    expect(formatShares([]).size).toBe(0);
  });
});

describe('number formats', () => {
  it('formats durations', () => {
    expect(formatSeconds(0)).toBe('0s');
    expect(formatSeconds(45)).toBe('45s');
    expect(formatSeconds(60)).toBe('1m');
    expect(formatSeconds(94)).toBe('1m 34s');
    expect(formatSeconds(3600)).toBe('1h');
    expect(formatSeconds(3 * 3600 + 5 * 60 + 9)).toBe('3h 5m');
    expect(formatSeconds(2 * 86400 + 3600)).toBe('2d 1h');
  });

  it('formats byte rates, CPU load and missing values', () => {
    expect(formatByteRate(0)).toBe('0 B/s');
    expect(formatByteRate(1023)).toBe('1023 B/s');
    expect(formatByteRate(1024 * 1024)).toBe('1.0 MiB/s');
    expect(formatByteRate(190 * 1024 * 1024)).toBe('190 MiB/s');
    expect(formatByteRate(null)).toBe('no data');
    expect(formatCpu(0.2)).toBe('20%');
    expect(formatCpu(0.004)).toBe('0.4%');
    expect(formatCpu(null)).toBe('no data');
    expect(formatNumber(300.4, ' W')).toBe('300 W');
    expect(formatNumber(null, ' W')).toBe('no data');
  });
});

describe('texts', () => {
  it('has a label for every phase and a sentence for every reason', () => {
    for (const phase of PHASE_ORDER) {
      expect(PHASE_LABELS[phase]).toBeTruthy();
    }
    for (const reason of UNCLASSIFIED_REASONS) {
      expect(REASON_TEXT[reason]).toBeTruthy();
    }
  });

  it('gives every label its own colour in both themes, and hatches missing data', () => {
    for (const isDark of [false, true]) {
      const backgrounds = PHASE_ORDER.map((phase) => phaseBackground(phase, isDark));
      expect(new Set(backgrounds).size).toBe(PHASE_ORDER.length);
      expect(phaseBackground('no-data', isDark)).toContain('repeating-linear-gradient');
    }
    expect(phaseBackground('compute', false)).not.toBe(phaseBackground('compute', true));
  });

  it('says why a job has no result', () => {
    expect(describeNotComputed({ state: 'not-computed', reason: 'not-started', queryCount: 0 })).toBe('The job has not started, or has no node.');
    expect(describeNotComputed({ state: 'not-computed', reason: 'too-short', stepSec: 240, queryCount: 2 })).toBe(
      'The job is too short: the phases need at least 5 buckets of 4m inside the run.'
    );
    expect(describeNotComputed({ state: 'not-computed', reason: 'too-many-nodes', maxNodes: 2000, nodeCount: 3500, queryCount: 0 })).toBe(
      'The job has 3500 nodes; the phases are computed for jobs of up to 2000 nodes. ' +
        'With more nodes, the per-node queries would exceed their size limit or leave too few buckets.'
    );
    expect(describeNotComputed({ state: 'not-computed', reason: 'no-gpus', queryCount: 1 })).toContain('allocated no GPU');
    expect(describeNotComputed({ state: 'not-computed', reason: 'no-gpu-telemetry', queryCount: 5 })).toBe(
      "The job's nodes report no GPU telemetry in the job's run."
    );
    expect(describeNotComputed({ state: 'not-computed', reason: 'shared-nodes', gpusReported: 16, gpusAllocated: 4, queryCount: 1 })).toBe(
      "The job's nodes report 16 GPUs and the job allocated 4. GPU telemetry is read per node, so the phases would mix this job with whatever runs on the other GPUs."
    );
  });

  it('builds a draft label that names the phase and asks for a review', () => {
    expect(draftLabel('checkpoint', undefined)).toEqual({
      category: 'phase-checkpoint',
      note: 'Detected by the job phase segmentation: Checkpoint / storage I/O. Review the window before saving.',
    });
    expect(draftLabel('unclassified', 'nodes-disagree').note).toContain('Unclassified (No majority');
    // Grafana drops what follows a second colon of a tag, so a category must not contain one.
    for (const phase of PHASE_ORDER) {
      expect(draftLabel(phase, undefined).category).toMatch(/^phase-[a-z-]+$/);
    }
  });
});

describe('describeIdleRun', () => {
  const NODES = ['node-a001', 'node-a002'];
  const MIB = 1024 * 1024;
  /** An idle run of 30 one-minute buckets on two nodes; node-a002 is the busier one, at 0.4 % CPU, and nothing is written. */
  const run = (overrides: Partial<IdleRunInfo> = {}): IdleRunInfo => ({
    fromSec: 1_750_000_020,
    toSec: 1_750_000_020 + 1800,
    bucketCount: 30,
    writeBurstBuckets: 0,
    storageWriteBytesPerSecond: 0,
    cpuBusiestNode: 0.004,
    cpuBusiestNodeIndex: 1,
    cpuBusiestNodeBuckets: 30,
    cpuMissingNodeCount: 0,
    cpuMissingNodes: [],
    ...overrides,
  });
  const START = 'Every reporting GPU idle for 30m; CPU load of the busiest node 0.4% (node-a002); ';

  it('says how long the GPUs were idle, names the busiest node with its CPU load, and states the writes', () => {
    expect(describeIdleRun(run(), NODES, 'stalled')).toBe(`${START}no storage write burst (median 0 B/s).`);
    expect(describeIdleRun(run({ cpuBusiestNode: 0.5, cpuBusiestNodeIndex: 0 }), NODES, 'stalled')).toBe(
      'Every reporting GPU idle for 30m; CPU load of the busiest node 50% (node-a001); no storage write burst (median 0 B/s).'
    );
  });

  it('says on a stalled stretch that a long checkpoint looks the same when a bucket of the run has a write burst, and only then', () => {
    // It is the only place that tells an operator that a stalled stretch may be a long checkpoint.
    const same = ': a long checkpoint with idle GPUs looks the same.';
    expect(describeIdleRun(run({ writeBurstBuckets: 1, storageWriteBytesPerSecond: 2048 }), NODES, 'stalled')).toBe(
      `${START}storage writes at burst level in 1 of 30 buckets (median 2.0 KiB/s)${same}`
    );
    expect(describeIdleRun(run({ writeBurstBuckets: 30, storageWriteBytesPerSecond: 300 * MIB }), NODES, 'stalled')).toBe(
      `${START}storage writes at burst level in 30 of 30 buckets (median 300 MiB/s)${same}`
    );
    // Writes below the burst level: the median is stated, and nothing is said about a checkpoint.
    const none = describeIdleRun(run({ writeBurstBuckets: 0, storageWriteBytesPerSecond: 2048 }), NODES, 'stalled');
    expect(none).toBe(`${START}no storage write burst (median 2.0 KiB/s).`);
    expect(none).not.toContain('checkpoint');
    // No write rate in the run: it is unknown, not "no burst".
    const unknown = describeIdleRun(run({ writeBurstBuckets: null, storageWriteBytesPerSecond: null }), NODES, 'stalled');
    expect(unknown).toBe(`${START}storage write rate unknown.`);
    expect(unknown).not.toContain('checkpoint');
    expect(unknown).not.toContain('burst');
  });

  it('says on a checkpoint stretch that a hang with busy CPUs and a log looks the same, and nothing of the kind on an unclassified one', () => {
    const busy = { cpuBusiestNode: 0.4, cpuBusiestNodeIndex: 0, writeBurstBuckets: 30, storageWriteBytesPerSecond: 2 * MIB };
    const start = 'Every reporting GPU idle for 30m; CPU load of the busiest node 40% (node-a001); storage writes at burst level in 30 of 30 buckets (median 2.0 MiB/s)';
    expect(describeIdleRun(run(busy), NODES, 'checkpoint')).toBe(`${start}: a hang that keeps the CPUs busy while a log is written looks the same.`);
    // An unclassified stretch claims neither a stall nor a checkpoint: the writes are stated without a remark.
    expect(describeIdleRun(run({ ...busy, writeBurstBuckets: 12 }), NODES, 'unclassified')).toBe(
      'Every reporting GPU idle for 30m; CPU load of the busiest node 40% (node-a001); storage writes at burst level in 12 of 30 buckets (median 2.0 MiB/s).'
    );
    // Without a burst there is no remark on a checkpoint stretch either.
    expect(describeIdleRun(run({ ...busy, writeBurstBuckets: 0 }), NODES, 'checkpoint')).not.toContain('looks the same');
  });

  it('says how many nodes of the job have no usable CPU load, and names them', () => {
    expect(describeIdleRun(run({ cpuBusiestNodeIndex: 1, cpuMissingNodeCount: 1, cpuMissingNodes: [0] }), NODES, 'stalled')).toBe(
      'Every reporting GPU idle for 30m; CPU load of the busiest node 0.4% (node-a002); no usable CPU load on 1 of 2 nodes (node-a001); ' +
        'no storage write burst (median 0 B/s).'
    );
    // No node has usable values: there is no busiest node to name.
    const none = { cpuBusiestNode: null, cpuBusiestNodeIndex: null, cpuBusiestNodeBuckets: 0 };
    expect(describeIdleRun(run({ ...none, cpuMissingNodeCount: 2, cpuMissingNodes: [0, 1] }), NODES, 'stalled')).toBe(
      'Every reporting GPU idle for 30m; no usable CPU load on 2 of 2 nodes (node-a001, node-a002); no storage write burst (median 0 B/s).'
    );
    expect(describeIdleRun(run({ ...none, cpuMissingNodeCount: 1, cpuMissingNodes: [0] }), ['node-a001'], 'stalled')).toBe(
      'Every reporting GPU idle for 30m; no usable CPU load on 1 of 1 node (node-a001); no storage write burst (median 0 B/s).'
    );
  });

  it('names at most the nodes that the result lists and counts the others', () => {
    const many = Array.from({ length: 64 }, (_, index) => `node-a${String(index + 1).padStart(3, '0')}`);
    const text = describeIdleRun(run({ cpuBusiestNodeIndex: 63, cpuMissingNodeCount: 8, cpuMissingNodes: [1, 2, 4, 5, 7] }), many, 'stalled');
    expect(text).toContain('CPU load of the busiest node 0.4% (node-a064); no usable CPU load on 8 of 64 nodes (node-a002, node-a003, node-a005, node-a006, node-a008 and 3 more); ');
    // Exactly as many as are listed: no "and 0 more".
    const five = describeIdleRun(run({ cpuBusiestNodeIndex: 63, cpuMissingNodeCount: 5, cpuMissingNodes: [1, 2, 4, 5, 7] }), many, 'stalled');
    expect(five).toContain('no usable CPU load on 5 of 64 nodes (node-a002, node-a003, node-a005, node-a006, node-a008); ');
  });

  it('says on how many buckets the busiest node is judged when it has values in fewer than half of them', () => {
    const thin = describeIdleRun(run({ cpuBusiestNode: 0.5, cpuBusiestNodeIndex: 0, cpuBusiestNodeBuckets: 14 }), NODES, 'stalled');
    expect(thin).toContain('CPU load of the busiest node 50% (node-a001, values in 14 of 30 buckets); ');
    // Half of the buckets is enough to say nothing.
    const half = describeIdleRun(run({ cpuBusiestNode: 0.5, cpuBusiestNodeIndex: 0, cpuBusiestNodeBuckets: 15 }), NODES, 'stalled');
    expect(half).toContain('CPU load of the busiest node 50% (node-a001); ');
  });

  it('describes the idle run of a real result: one node of two without CPU values', () => {
    const row = (letters: string, working: number, idle: number) => Float64Array.from([...letters].map((letter) => (letter === 'W' ? working : idle)));
    const gpu = 'WWWWWWWWWWiiiiiiiiiiiiiiiiiiii';
    const silent = Float64Array.from([...gpu].map((letter) => (letter === 'W' ? 0.2 : NaN)));
    const result = segmentPhases({
      startSec: 1200,
      stepSec: 60,
      bucketCount: gpu.length,
      nodeCount: 2,
      signals: {
        gpuPower: [row(gpu, 300, 60), row(gpu, 300, 60)],
        gpuUtilMean: [row(gpu, 95, 0), row(gpu, 95, 0)],
        gpuUtilMax: [row(gpu, 100, 0), row(gpu, 100, 0)],
        cpuBusy: [silent, row(gpu, 0.2, 0.005)],
      },
    });
    expect(result.segments.map((segment) => segment.phase)).toEqual(['compute', 'unclassified']);
    expect(result.segments[1].reason).toBe('gpu-idle-cpu-unknown');
    expect(describeIdleRun(result.segments[1].idleRun!, NODES, result.segments[1].phase)).toBe(
      'Every reporting GPU idle for 20m; CPU load of the busiest node 0.5% (node-a002); no usable CPU load on 1 of 2 nodes (node-a001); storage write rate unknown.'
    );
  });
});

function analysisOf(overrides: Partial<JobPhasesAnalysis> = {}): JobPhasesAnalysis {
  const row = (letters: string, working: number, idle: number) => Float64Array.from([...letters].map((letter) => (letter === 'W' ? working : idle)));
  const gpu = 'iiWWWWWWWWiiiiiiiiiiii';
  const result = segmentPhases({
    startSec: 1200,
    stepSec: 60,
    bucketCount: gpu.length,
    nodeCount: 2,
    signals: {
      gpuPower: [row(gpu, 300, 60), row(gpu, 300, 60)],
      gpuUtilMean: [row(gpu, 95, 0), row(gpu, 95, 0)],
      gpuUtilMax: [row(gpu, 100, 0), row(gpu, 100, 0)],
      cpuBusy: [row(gpu, 0.2, 0.004), row(gpu, 0.2, 0.004)],
    },
  });
  return {
    window: { startSec: 1200, endSec: 1200 + 60 * gpu.length, stepSec: 60, bucketCount: gpu.length, runStartSec: 1147, runEndSec: 2527, running: false, scrapeSec: 15, scrapeMeasured: true },
    result,
    signals: [
      { signal: 'gpuUtilMax', metrics: ['DCGM_FI_DEV_GPU_UTIL'], status: 'ok', coverage: 1 },
      { signal: 'gpuUtilMean', metrics: ['DCGM_FI_DEV_GPU_UTIL'], status: 'ok', coverage: 1 },
      { signal: 'gpuPower', metrics: ['DCGM_FI_DEV_POWER_USAGE'], status: 'ok', coverage: 0.987 },
      { signal: 'cpuBusy', metrics: ['node_cpu_seconds_total'], status: 'ok', coverage: 1 },
      { signal: 'storageWrite', metrics: ['node_disk_written_bytes_total'], status: 'ok', coverage: 1 },
      { signal: 'network', metrics: ['node_network_receive_bytes_total', 'node_network_transmit_bytes_total'], status: 'ok', coverage: 1 },
    ],
    nodes: ['node-a001', 'node-a002'],
    thresholds: { idleGpuUtilizationPercent: 5, stallMinSeconds: 600, checkpointMinWriteBytesPerSecond: 1024 * 1024 },
    gpuCounts: { perNode: [4, 4], total: 8 },
    gpusAllocated: 8,
    jobState: 'COMPLETED',
    droppedPoints: 0,
    queryCount: 8,
    ...overrides,
  };
}

describe('what the result is based on', () => {
  it('lists each signal once with its metrics and coverage, rounded down', () => {
    expect(buildBasis(analysisOf())).toEqual([
      { signal: 'gpuUtilMax', label: 'GPU utilization', metrics: 'DCGM_FI_DEV_GPU_UTIL', status: 'used, 100% of node buckets', available: true },
      { signal: 'gpuPower', label: 'GPU power', metrics: 'DCGM_FI_DEV_POWER_USAGE', status: 'used, 98% of node buckets', available: true },
      { signal: 'cpuBusy', label: 'CPU load', metrics: 'node_cpu_seconds_total', status: 'used, 100% of node buckets', available: true },
      { signal: 'storageWrite', label: 'Storage write rate', metrics: 'node_disk_written_bytes_total', status: 'used, 100% of node buckets', available: true },
      {
        signal: 'network',
        label: 'Network rate',
        metrics: 'node_network_receive_bytes_total, node_network_transmit_bytes_total',
        status: 'used, 100% of node buckets',
        available: true,
      },
    ]);
  });

  it('names a signal that is missing or not usable', () => {
    const analysis = analysisOf();
    analysis.signals[3] = { signal: 'cpuBusy', metrics: ['node_cpu_seconds_total'], status: 'invalid', coverage: 0 };
    analysis.signals[4] = { signal: 'storageWrite', metrics: ['node_disk_written_bytes_total'], status: 'no-series', coverage: 0 };
    const basis = buildBasis(analysis);
    expect(basis.map((line) => [line.signal, line.status, line.available])).toEqual([
      ['gpuUtilMax', 'used, 100% of node buckets', true],
      ['gpuPower', 'used, 98% of node buckets', true],
      ['cpuBusy', 'values not usable', false],
      ['storageWrite', 'no series', false],
      ['network', 'used, 100% of node buckets', true],
    ]);
  });

  it('states no limit when every signal is there', () => {
    expect(buildLimitNotes(analysisOf())).toEqual([]);
    expect(buildCoverageNotes(analysisOf())).toEqual([]);
  });

  it('states what each missing signal means for the result', () => {
    const analysis = analysisOf({ droppedPoints: 3 });
    analysis.signals = analysis.signals.filter((report) => report.signal === 'gpuPower');
    analysis.window.scrapeMeasured = false;
    analysis.window.scrapeSec = 30;
    expect(buildLimitNotes(analysis)).toEqual([
      'Without GPU utilization, idle cannot be proven from power alone: no stall is reported.',
      'Without a storage write series, no checkpoint is reported: GPU dips stay unclassified.',
      'Without a CPU series, no stall is reported: a stall needs idle CPUs, so idle GPUs stay unclassified.',
      'The GPU and CPU scrape interval could not be measured; 30 s is assumed.',
      '3 points of the responses were not on the bucket grid and were dropped.',
    ]);
    const utilOnly = analysisOf();
    utilOnly.signals = utilOnly.signals.filter((report) => report.signal !== 'gpuPower');
    expect(buildLimitNotes(utilOnly)).toEqual([
      'Without GPU power, the working level is judged on utilization alone: a GPU that spins at full utilization without doing work is not seen.',
    ]);
  });

  it('says "without a series" only when there is none, and otherwise what was wrong with the series that exists', () => {
    const analysis = analysisOf();
    const cpu = { signal: 'cpuBusy' as const, metrics: ['node_cpu_seconds_total'] };
    const storage = { signal: 'storageWrite' as const, metrics: ['lustre_write_bytes_total'] };

    analysis.signals[3] = { ...cpu, status: 'no-series', coverage: 0 };
    analysis.signals[4] = { ...storage, status: 'no-series', coverage: 0 };
    expect(buildLimitNotes(analysis)).toEqual([
      'Without a storage write series, no checkpoint is reported: GPU dips stay unclassified.',
      'Without a CPU series, no stall is reported: a stall needs idle CPUs, so idle GPUs stay unclassified.',
    ]);

    // The series exist: the notes must not say "without a series".
    analysis.signals[3] = { ...cpu, status: 'invalid', coverage: 0.8, values: 148, unusableValues: 30 };
    analysis.signals[4] = { ...storage, status: 'too-few-samples', coverage: 0 };
    const notes = buildLimitNotes(analysis);
    expect(notes).toEqual([
      "Storage write rate: lustre_write_bytes_total has series for the job's nodes, but no bucket of 1m holds the two samples that a rate needs. " +
        'As without the series, no checkpoint is reported: GPU dips stay unclassified.',
      'CPU load: 30 of 148 values are outside 0 to 100%, more than a tenth, so the signal is not used. ' +
        'As without the series, no stall is reported: a stall needs idle CPUs, so idle GPUs stay unclassified.',
    ]);
    expect(notes.join(' ')).not.toMatch(/Without a (CPU|storage write) series/);

    // Points beside the bucket grid are another cause, and the network decides no phase.
    analysis.signals[4] = { ...storage, status: 'invalid', coverage: 0 };
    analysis.signals[3] = { ...cpu, status: 'ok', coverage: 1 };
    analysis.signals[5] = { signal: 'network', metrics: ['node_network_receive_bytes_total'], status: 'too-few-samples', coverage: 0 };
    expect(buildLimitNotes(analysis)).toEqual([
      'Storage write rate: the backend returned its points beside the bucket grid, so the signal is not used. ' +
        'As without the series, no checkpoint is reported: GPU dips stay unclassified.',
      "Network rate: node_network_receive_bytes_total has series for the job's nodes, but no bucket of 1m holds the two samples that a rate needs. " +
        'Its column shows no data; it decides no phase.',
    ]);
  });

  it('says how many CPU values were left out when the signal is still used', () => {
    const analysis = analysisOf();
    analysis.signals[3] = { signal: 'cpuBusy', metrics: ['node_cpu_seconds_total'], status: 'ok', coverage: 0.98, values: 148, unusableValues: 2 };
    expect(buildLimitNotes(analysis)).toEqual([
      'CPU load: 2 of 148 values were not usable (outside 0 to 100%) and left out; the other values are used. ' +
        'A node exporter that answers late moves CPU time from one bucket into the next.',
    ]);
    analysis.signals[3].unusableValues = 1;
    expect(buildLimitNotes(analysis)[0]).toMatch(/^CPU load: 1 of 148 values was not usable \(outside 0 to 100%\) and left out;/);
    analysis.signals[3].unusableValues = 2;
    expect(buildBasis(analysis).find((line) => line.signal === 'cpuBusy')?.status).toBe('used, 98% of node buckets; 2 of 148 values left out');
    analysis.signals[3] = { signal: 'cpuBusy', metrics: ['node_cpu_seconds_total'], status: 'invalid', coverage: 0.5, values: 148, unusableValues: 74 };
    expect(buildBasis(analysis).find((line) => line.signal === 'cpuBusy')?.status).toBe('values not usable: 74 of 148 outside 0 to 100%');
  });

  it('names a counter that is scraped more slowly than the buckets need, its interval and what that does', () => {
    const analysis = analysisOf();
    analysis.signals[4] = { signal: 'storageWrite', metrics: ['lustre_write_bytes_total'], status: 'ok', coverage: 1, scrapeSec: 300, rateWindowSec: 1200 };
    analysis.signals[5] = { signal: 'network', metrics: ['node_network_receive_bytes_total'], status: 'ok', coverage: 1, scrapeSec: 60, rateWindowSec: 240 };
    expect(buildLimitNotes(analysis)).toEqual([
      'Storage write rate (lustre_write_bytes_total) is scraped every 300 s, too slowly for buckets of 1m. Its rate is read over 20m around every bucket, ' +
        'so a burst is spread over 20m: a GPU dip within 10m of a write burst can read as a checkpoint, and a short burst can fall under the burst level.',
      'Network rate (node_network_receive_bytes_total) is scraped every 60 s, too slowly for buckets of 1m. Its rate is read over 4m around every bucket, ' +
        'so a burst is spread over 4m.',
    ]);
    // A counter that fits the buckets gets no note.
    analysis.signals[4] = { signal: 'storageWrite', metrics: ['lustre_write_bytes_total'], status: 'ok', coverage: 1, scrapeSec: 15, rateWindowSec: 60 };
    analysis.signals[5] = { signal: 'network', metrics: ['node_network_receive_bytes_total'], status: 'ok', coverage: 1, scrapeSec: 15, rateWindowSec: 60 };
    expect(buildLimitNotes(analysis)).toEqual([]);
  });

  it('notes a CPU or write series that covers little of the window', () => {
    const analysis = analysisOf();
    analysis.signals[3] = { signal: 'cpuBusy', metrics: ['node_cpu_seconds_total'], status: 'ok', coverage: 0.899 };
    analysis.signals[4] = { signal: 'storageWrite', metrics: ['node_disk_written_bytes_total'], status: 'ok', coverage: 0.5 };
    analysis.signals[5] = { signal: 'network', metrics: ['node_network_receive_bytes_total'], status: 'ok', coverage: 0.1 };
    expect(buildLimitNotes(analysis)).toEqual([
      'CPU load has usable values in only 89% of the node buckets. An idle stretch in which a node has CPU values in fewer than half of the buckets is not reported as a stall.',
      'Storage write rate has usable values in only 50% of the node buckets. A GPU dip in a bucket without any write sample is unclassified, and the write rate counts only the nodes that report.',
    ]);
    analysis.signals[3].coverage = 0.9;
    analysis.signals[4].coverage = 1;
    expect(buildLimitNotes(analysis)).toEqual([]);
  });

  it('names silent nodes and a GPU count that does not match the allocation', () => {
    const analysis = analysisOf({ gpuCounts: { perNode: [4, 2], total: 6 } });
    analysis.result.silentNodes = [1];
    expect(buildCoverageNotes(analysis)).toEqual([
      '1 of 2 nodes reported no GPU telemetry in the window (node-a002). A job phase needs more than half of the nodes, and a stall needs all of them.',
      'The nodes report 6 GPUs and the job allocated 8. The idle test covers the GPUs that report.',
    ]);
    expect(buildCoverageNotes(analysisOf({ gpusAllocated: 0 }))).toEqual([
      "Slurm records no GPU count for this job, so the plugin cannot check that the nodes' GPUs are all the job's.",
    ]);
  });

  it('describes the resolution and the edges that are not analysed', () => {
    expect(describeWindow(analysisOf())).toEqual({
      resolution:
        '22 buckets of 1m (GPU and CPU scrape interval 15 s). A stretch shorter than about one bucket is not visible, and a boundary is right to within one bucket.',
      edges: '1m at the edges of the run is outside the buckets and not analysed.',
    });
    const exact = analysisOf();
    exact.window.runStartSec = exact.window.startSec;
    exact.window.runEndSec = exact.window.endSec;
    expect(describeWindow(exact).edges).toBeNull();
  });

  it('orders the totals and finds a stall that lasts until now', () => {
    const analysis = analysisOf();
    expect(orderedTotals(analysis).map((item) => item.phase)).toEqual(['init', 'compute', 'stalled']);
    expect(stalledNowSeconds(analysis)).toBeNull();
    analysis.window.running = true;
    analysis.jobState = 'RUNNING';
    expect(stalledNowSeconds(analysis)).toBe(720);
  });

  describe('idle GPUs at the end of a running job that are not a stall', () => {
    const row = (letters: string, working: number, idle: number) => Float64Array.from([...letters].map((letter) => (letter === 'W' ? working : idle)));
    /** A job of two nodes that computes for 10 minutes; then every GPU is idle. `cpu` is the CPU load of the second node while idle (NaN: no value). */
    const endingIdle = (idleMinutes: number, cpu: number) => {
      const gpu = 'W'.repeat(10) + 'i'.repeat(idleMinutes);
      const result = segmentPhases({
        startSec: 1200,
        stepSec: 60,
        bucketCount: gpu.length,
        nodeCount: 2,
        signals: {
          gpuPower: [row(gpu, 300, 60), row(gpu, 300, 60)],
          gpuUtilMean: [row(gpu, 95, 0), row(gpu, 95, 0)],
          gpuUtilMax: [row(gpu, 100, 0), row(gpu, 100, 0)],
          cpuBusy: [row(gpu, 0.2, 0.004), row(gpu, 0.2, cpu)],
        },
      });
      const analysis = analysisOf({ result, jobState: 'RUNNING' });
      analysis.window.running = true;
      return analysis;
    };

    it('is the last stretch when a node has no CPU values or works on its CPUs', () => {
      const unknown = endingIdle(20, NaN);
      expect(stalledNowSeconds(unknown)).toBeNull();
      expect(idleNowWithoutStall(unknown)).toMatchObject({ phase: 'unclassified', reason: 'gpu-idle-cpu-unknown', idleRun: { bucketCount: 20, cpuMissingNodes: [1] } });
      expect(idleNowWithoutStall(endingIdle(20, 0.5))).toMatchObject({ phase: 'unclassified', reason: 'gpu-idle-cpu-busy' });
    });

    it('is nothing for a stall, which has its own warning', () => {
      const stalled = endingIdle(20, 0.004);
      expect(stalledNowSeconds(stalled)).toBe(1200);
      expect(idleNowWithoutStall(stalled)).toBeNull();
    });

    it('is nothing while the GPUs have been idle for less than the stall time', () => {
      // Unclassified at the end, but not an idle run of the stall time: nothing is said about a stall.
      const short = endingIdle(5, NaN);
      const last = short.result.segments[short.result.segments.length - 1];
      expect(last.phase).toBe('unclassified');
      expect(last.idleRun).toBeUndefined();
      expect(idleNowWithoutStall(short)).toBeNull();
    });

    it('is nothing for a job that is not running', () => {
      const finished = endingIdle(20, NaN);
      finished.window.running = false;
      expect(idleNowWithoutStall(finished)).toBeNull();
      const suspended = endingIdle(20, NaN);
      suspended.jobState = 'SUSPENDED';
      expect(idleNowWithoutStall(suspended)).toBeNull();
    });
  });

  it('explains idle GPUs of a suspended job as the suspension, without a stall warning', () => {
    const analysis = analysisOf({ jobState: 'SUSPENDED' });
    analysis.window.running = true;
    expect(stalledNowSeconds(analysis)).toBeNull();
    expect(buildCoverageNotes(analysis)).toEqual([
      'Slurm records the job as suspended. A suspended job holds its GPUs without using them, so idle GPUs at the end of the window are the suspension, not a hang.',
    ]);
  });

  it.each(['PENDING', 'COMPLETING', 'REQUEUED', 'STOPPED', 'RESIZING'])(
    'does not warn "stalled now" for a job without an end time that Slurm records as %s, and says so',
    (jobState) => {
      const analysis = analysisOf({ jobState });
      analysis.window.running = true;
      expect(stalledNowSeconds(analysis)).toBeNull();
      expect(buildCoverageNotes(analysis)).toEqual([
        `Slurm records the job as ${jobState} without an end time, so the window ends at the present. ` +
          'The job may not be running: idle GPUs at the end of the window are not reported as "stalled now".',
      ]);
    }
  );

  it('adds no note about the state for a finished job', () => {
    expect(buildCoverageNotes(analysisOf({ jobState: 'FAILED' }))).toEqual([]);
  });
});

describe('buildTimelineMarks', () => {
  const START = 6000;
  const stretch = (phase: PhaseId, fromSec: number, toSec: number): PhaseSegment => ({ phase, fromSec, toSec });
  /** Stretches of the given lengths, alternating between two labels. */
  const alternating = (lengths: number[], first: PhaseId = 'compute', second: PhaseId = 'unclassified'): PhaseSegment[] => {
    let cursor = START;
    return lengths.map((length, index) => {
      const item = stretch(index % 2 === 0 ? first : second, cursor, cursor + length);
      cursor += length;
      return item;
    });
  };
  const secondsByPhase = (marks: TimelineMark[]) => {
    const seconds = new Map<PhaseId, number>();
    for (const mark of marks) {
      for (const { phase, share } of mark.shares) {
        seconds.set(phase, (seconds.get(phase) ?? 0) + share * (mark.toSec - mark.fromSec));
      }
    }
    return seconds;
  };

  it('draws every stretch as a block of its own when none is shorter than 1/360 of the window', () => {
    const segments = alternating([360, 3000, 100, 3740]);
    const marks = buildTimelineMarks(segments, START, START + 7200);
    expect(marks.map((mark) => [mark.fromSec - START, mark.toSec - START, mark.segments.length])).toEqual([
      [0, 360, 1],
      [360, 3360, 1],
      [3360, 3460, 1],
      [3460, 7200, 1],
    ]);
    expect(marks.every((mark) => mark.shares.length === 1 && mark.shares[0].share === 1)).toBe(true);
  });

  it('keeps one short stretch between two long ones as a block at its true place', () => {
    // 10 seconds of 7200: far under 1/360 of the window (20 s), but with long neighbours.
    const marks = buildTimelineMarks(alternating([3000, 10, 4190]), START, START + 7200);
    expect(marks.map((mark) => [mark.fromSec - START, mark.toSec - START])).toEqual([
      [0, 3000],
      [3000, 3010],
      [3010, 7200],
    ]);
  });

  it('draws a run of short stretches as one block with the shares of its labels', () => {
    // A day of one-minute stretches (1/1440 of the window each), then two long stretches.
    const lengths = [...Array(1440).fill(60), 43_200, 43_200];
    const segments = alternating(lengths);
    const marks = buildTimelineMarks(segments, START, START + 172_800);
    expect(marks.map((mark) => mark.segments.length)).toEqual([1440, 1, 1]);
    expect(marks[0]).toMatchObject({ fromSec: START, toSec: START + 86_400 });
    expect(marks[0].shares).toEqual([
      { phase: 'compute', share: 0.5 },
      { phase: 'unclassified', share: 0.5 },
    ]);
    expect(describeMixedMark(marks[0])).toBe('1440 stretches, each too short to draw on its own: 50.0% Compute + collective, 50.0% Unclassified');
  });

  it('uses 1/360 of the window as the limit: a stretch of exactly that length is not short', () => {
    const atLimit = buildTimelineMarks(alternating([20, 20, 20, 7140]), START, START + 7200);
    expect(atLimit.map((mark) => mark.segments.length)).toEqual([1, 1, 1, 1]);
    const below = buildTimelineMarks(alternating([19, 19, 19, 7143]), START, START + 7200);
    expect(below.map((mark) => mark.segments.length)).toEqual([3, 1]);
  });

  it('keeps the time of every label and tiles the window, whatever the stretches', () => {
    let state = 99;
    const random = () => {
      state = (state * 1103515245 + 12345) % 2147483648;
      return state / 2147483648;
    };
    for (let round = 0; round < 50; round++) {
      const lengths = Array.from({ length: 1 + Math.floor(random() * 400) }, () => (random() < 0.7 ? 60 : 60 * (1 + Math.floor(random() * 200))));
      const phases: PhaseId[] = ['init', 'compute', 'checkpoint', 'stalled', 'unclassified', 'no-data'];
      let cursor = START;
      const segments = lengths.map((length) => {
        const item = stretch(phases[Math.floor(random() * phases.length)], cursor, cursor + length);
        cursor += length;
        return item;
      });
      const marks = buildTimelineMarks(segments, START, cursor);
      // No gap and no overlap: each block starts where the one before it ends, from the start to the end of the window.
      expect(marks[0].fromSec).toBe(START);
      expect(marks[marks.length - 1].toSec).toBe(cursor);
      marks.slice(1).forEach((mark, index) => expect(mark.fromSec).toBe(marks[index].toSec));
      // The blocks hold every stretch once, in order.
      expect(marks.flatMap((mark) => mark.segments)).toEqual(segments);
      // The shares of a block add up to 1, and over all blocks each label keeps its seconds.
      marks.forEach((mark) => expect(mark.shares.reduce((sum, item) => sum + item.share, 0)).toBeCloseTo(1, 12));
      const drawn = secondsByPhase(marks);
      for (const phase of phases) {
        const real = segments.filter((item) => item.phase === phase).reduce((sum, item) => sum + item.toSec - item.fromSec, 0);
        expect(drawn.get(phase) ?? 0).toBeCloseTo(real, 6);
      }
    }
  });
});

describe('buildMarkerLanes', () => {
  const START = 0;
  const DAY = 86_400;
  const stretch = (phase: PhaseId, fromSec: number, toSec: number): PhaseSegment => ({ phase, fromSec, toSec });
  const lanesOf = (segments: PhaseSegment[], endSec: number) => buildMarkerLanes(buildTimelineMarks(segments, START, endSec), START, endSec);

  it('marks a block that is narrower than 1/120 of the window, at its centre', () => {
    // Five days of compute with a ten-minute checkpoint: 1/720 of the window, under half a pixel on a narrow page.
    const segments = [stretch('compute', 0, 2 * DAY), stretch('checkpoint', 2 * DAY, 2 * DAY + 600), stretch('compute', 2 * DAY + 600, 5 * DAY)];
    expect(lanesOf(segments, 5 * DAY)).toEqual([
      { phase: 'checkpoint', markers: [{ centerPercent: (100 * (2 * DAY + 300)) / (5 * DAY), fromSec: 2 * DAY, toSec: 2 * DAY + 600 }] },
    ]);
  });

  it('uses 1/120 of the window as the limit', () => {
    const at = [stretch('compute', 0, 11_900), stretch('checkpoint', 11_900, 12_000)];
    expect(lanesOf(at, 12_000)).toEqual([]);
    const below = [stretch('compute', 0, 11_901), stretch('checkpoint', 11_901, 12_000)];
    expect(lanesOf(below, 12_000).map((lane) => lane.phase)).toEqual(['checkpoint']);
  });

  it('marks a label whose band in a block of several stretches is lower than a sixth of the bar', () => {
    // An hour of one-minute stretches (one block): 51 minutes compute, 8 unclassified, 1 checkpoint; then 119 hours of compute.
    const segments: PhaseSegment[] = [];
    for (let minute = 0; minute < 60; minute++) {
      const phase: PhaseId = minute === 30 ? 'checkpoint' : minute % 7 === 6 ? 'unclassified' : 'compute';
      segments.push(stretch(phase, minute * 60, (minute + 1) * 60));
    }
    segments.push(stretch('compute', 3600, 120 * 3600));
    const lanes = lanesOf(segments, 120 * 3600);
    // The block of the first hour is 1/120 of the window: wide enough. Compute fills most of it; the others are bands under a sixth.
    expect(lanes.map((lane) => [lane.phase, lane.markers.length])).toEqual([
      ['checkpoint', 1],
      ['unclassified', 1],
    ]);
    expect(lanes[0].markers[0].centerPercent).toBeCloseTo((100 * 1800) / (120 * 3600), 10);
  });

  it('uses a sixth of the bar as the limit for a band: a quarter needs no mark', () => {
    // One block of one-minute stretches over the whole window: three quarters compute, one quarter unclassified.
    const segments: PhaseSegment[] = [];
    for (let minute = 0; minute < 720; minute++) {
      segments.push(stretch(minute % 4 === 3 ? 'unclassified' : 'compute', minute * 60, (minute + 1) * 60));
    }
    expect(buildTimelineMarks(segments, START, 720 * 60)).toHaveLength(1);
    expect(lanesOf(segments, 720 * 60)).toEqual([]);
    // One seventh is under the limit.
    const seventh = segments.map((item, minute) => stretch(minute % 7 === 6 ? 'unclassified' : 'compute', item.fromSec, item.toSec));
    expect(lanesOf(seventh, 720 * 60).map((lane) => lane.phase)).toEqual(['unclassified']);
  });

  it('orders the lanes like the legend and gives every label that is too small a lane', () => {
    const tiny = (phase: PhaseId, index: number) => stretch(phase, index * 100_000, index * 100_000 + 60);
    const order: PhaseId[] = ['no-data', 'stalled', 'init', 'unclassified', 'checkpoint'];
    const segments: PhaseSegment[] = [];
    order.forEach((phase, index) => {
      segments.push(tiny(phase, index), stretch('compute', index * 100_000 + 60, (index + 1) * 100_000));
    });
    expect(lanesOf(segments, 500_000).map((lane) => lane.phase)).toEqual(['init', 'checkpoint', 'stalled', 'unclassified', 'no-data']);
  });

  it('needs no mark when every block and band is large enough', () => {
    const segments = [stretch('init', 0, 300), stretch('compute', 300, 4500), stretch('checkpoint', 4500, 4680), stretch('stalled', 4680, 5820)];
    expect(lanesOf(segments, 5820)).toEqual([]);
  });
});
