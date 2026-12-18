import React, { useCallback, useRef, useState } from 'react';
import { TimeRange } from '@grafana/data';
import { LoadingPlaceholder, RadioButtonGroup, TimeRangePicker, useTheme2 } from '@grafana/ui';
import { QueueJob } from '../../api/types';
import { formatWait, waitSeconds } from './queue';
import { effectiveEndTime, formatDuration, formatTimestamp } from './jobTime';
import { getJobStateTimelineColor, jobTimelineLegend } from './jobStateStyles';
import {
  DEFAULT_TIMELINE_RAW_TO,
  loadInitialTimelineTimeRange,
  makeAbsoluteTimeRange,
  makeRelativeTimeRange,
  persistTimelineTimeRange,
  resolveTimelineRange,
  ResolvedTimelineRange,
} from './timelineRange';

interface QueueWindow extends ResolvedTimelineRange {
  asOf: number;
}

interface Props<T extends QueueJob> {
  queue?: QueueWindow;
  jobs: T[];
  loading: boolean;
  hasMore?: boolean;
  loadingMore?: boolean;
  loadedCount?: number;
  totalCount?: number;
  onLoadMore?: () => void;
  timeRange?: TimeRange;
  onTimeRangeChange?: (range: TimeRange) => void;
  onOpenJob: (job: T) => void;
}

const WAIT_PATTERN = 'repeating-linear-gradient(135deg, #FF9830 0 4px, #995700 4px 8px)';

const TIMELINE_DEFAULT_HEIGHT = 360;
const TIMELINE_MIN_HEIGHT = 120;
const TIMELINE_MAX_HEIGHT = 1200;
const TIMELINE_LABEL_COLUMN_WIDTH = 220;
const TIMELINE_MIN_WIDTH = 640;
const TIMELINE_MIN_RANGE_SECONDS = 60;
const RESIZE_HANDLE_HEIGHT = 6;
const LOAD_MORE_SCROLL_THRESHOLD_PX = 48;

export const TIME_RANGE_PRESETS = [
  { label: '1h', value: 'now-1h' },
  { label: '6h', value: 'now-6h' },
  { label: '12h', value: 'now-12h' },
  { label: '24h', value: 'now-24h' },
  { label: '2d', value: 'now-2d' },
  { label: '7d', value: 'now-7d' },
];

function buildBarLabel(job: QueueJob, widthPct: number): string {
  const nodeLabel = `${job.nodeCount} node${job.nodeCount === 1 ? '' : 's'}`;
  if (widthPct >= 50) {
    return `${job.partition} / ${job.user} / ${nodeLabel}`;
  }
  if (widthPct >= 15) {
    return `${job.partition} / ${job.user}`;
  }
  if (widthPct >= 5) {
    return job.partition;
  }
  return '';
}

function buildBarTitle(job: QueueJob, end: number, queue?: QueueWindow): string {
  return [
    `Job ID: ${job.jobId}`,
    `Name: ${job.name}`,
    `State: ${job.state}`,
    `Partition: ${job.partition}`,
    `User: ${job.user}`,
    `Nodes: ${job.nodeCount}`,
    ...(queue ? [`Submitted: ${formatTimestamp(job.submitTime)}`, `Wait: ${formatWait(waitSeconds(job, queue.asOf))}`] : []),
    `Start: ${formatTimestamp(job.startTime)}`,
    `End: ${job.endTime > 0 ? formatTimestamp(job.endTime) : job.startTime ? 'In progress' : '-'}`,
    `Elapsed: ${job.startTime ? formatDuration(end - job.startTime) : '-'}`,
  ].join('\n');
}

function buildTicks(start: number, end: number): number[] {
  const range = end - start;
  return Array.from({ length: 5 }, (_, index) => start + Math.round((range * index) / 4));
}

export function JobTimeline<T extends QueueJob>({
  queue,
  jobs,
  loading,
  hasMore = false,
  loadingMore = false,
  loadedCount = 0,
  totalCount = 0,
  onLoadMore,
  timeRange: controlledTimeRange,
  onTimeRangeChange,
  onOpenJob,
}: Props<T>) {
  const theme = useTheme2();
  const [localTimeRange, setLocalTimeRange] = useState<TimeRange>(() => loadInitialTimelineTimeRange());
  const timeRange = controlledTimeRange ?? localTimeRange;
  const [timeZone, setTimeZone] = useState('browser');
  const [height, setHeight] = useState(TIMELINE_DEFAULT_HEIGHT);
  const dragRef = useRef<{ startY: number; startHeight: number } | null>(null);

  const updateTimeRange = useCallback((next: TimeRange) => {
    setLocalTimeRange(next);
    persistTimelineTimeRange(next);
    onTimeRangeChange?.(next);
  }, [onTimeRangeChange]);

  const onMoveBackward = useCallback(() => {
    const { from: start, to: end } = resolveTimelineRange(timeRange);
    const half = Math.floor((end - start) / 2);
    updateTimeRange(makeAbsoluteTimeRange((start - half) * 1000, (end - half) * 1000));
  }, [timeRange, updateTimeRange]);

  const onMoveForward = useCallback(() => {
    const { from: start, to: end } = resolveTimelineRange(timeRange);
    const half = Math.floor((end - start) / 2);
    updateTimeRange(makeAbsoluteTimeRange((start + half) * 1000, (end + half) * 1000));
  }, [timeRange, updateTimeRange]);

  const onZoom = useCallback(() => {
    const { from: start, to: end } = resolveTimelineRange(timeRange);
    const half = Math.floor((end - start) / 2);
    updateTimeRange(makeAbsoluteTimeRange((start - half) * 1000, (end + half) * 1000));
  }, [timeRange, updateTimeRange]);

  const activePreset = typeof timeRange.raw.from === 'string' && timeRange.raw.to === 'now'
    ? timeRange.raw.from
    : undefined;

  const onSelectPreset = useCallback(
    (value: string) => {
      updateTimeRange(makeRelativeTimeRange(value, DEFAULT_TIMELINE_RAW_TO));
    },
    [updateTimeRange]
  );

  const onResizeStart = useCallback(
    (event: React.PointerEvent) => {
      event.preventDefault();
      const target = event.currentTarget as HTMLElement;
      target.setPointerCapture(event.pointerId);
      dragRef.current = { startY: event.clientY, startHeight: height };
    },
    [height]
  );

  const onResizeMove = useCallback((event: React.PointerEvent) => {
    if (!dragRef.current) {
      return;
    }
    const delta = event.clientY - dragRef.current.startY;
    setHeight(Math.min(TIMELINE_MAX_HEIGHT, Math.max(TIMELINE_MIN_HEIGHT, dragRef.current.startHeight + delta)));
  }, []);

  const onResizeEnd = useCallback(() => {
    dragRef.current = null;
  }, []);

  const onTimelineScroll = useCallback(
    (event: React.UIEvent<HTMLDivElement>) => {
      if (!hasMore || loadingMore || !onLoadMore) {
        return;
      }

      const target = event.currentTarget;
      const distanceToBottom = target.scrollHeight - target.scrollTop - target.clientHeight;
      if (distanceToBottom <= LOAD_MORE_SCROLL_THRESHOLD_PX) {
        onLoadMore();
      }
    },
    [hasMore, loadingMore, onLoadMore]
  );

  if (loading) {
    return <LoadingPlaceholder text="Loading job timeline..." />;
  }

  const resolved = queue ?? resolveTimelineRange(timeRange);
  const timelineJobs = jobs.filter((job) =>
    job.startTime > 0 || (queue && job.state === 'PENDING' && job.submitTime > 0 && job.submitTime <= queue.asOf)
  );

  return (
    <section style={{ marginBottom: 16 }}>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8, marginBottom: 8 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
          <h2 style={{ fontSize: 18, margin: 0, color: theme.colors.text.primary }}>Job Timeline</h2>
          <RadioButtonGroup
            size="sm"
            options={TIME_RANGE_PRESETS}
            value={activePreset}
            onChange={onSelectPreset}
          />
        </div>
        <TimeRangePicker
          value={timeRange}
          onChange={updateTimeRange}
          onChangeTimeZone={setTimeZone}
          timeZone={timeZone}
          onMoveBackward={onMoveBackward}
          onMoveForward={onMoveForward}
          onZoom={onZoom}
        />
      </div>
      <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap', marginBottom: 12 }}>
        {queue && (
          <span style={{ display: 'flex', alignItems: 'center', gap: 6, fontSize: 12 }}>
            <span aria-hidden="true" style={{ width: 18, height: 10, background: WAIT_PATTERN }} /> Queue wait
          </span>
        )}
        {jobTimelineLegend.map((item) => (
          <div
            key={item.label}
            style={{ display: 'flex', alignItems: 'center', gap: 6, fontSize: 12, color: theme.colors.text.secondary }}
          >
            <span
              aria-hidden="true"
              style={{
                width: 10,
                height: 10,
                borderRadius: theme.shape.radius.pill,
                background: item.color,
                flexShrink: 0,
              }}
            />
            <span>{item.label}</span>
          </div>
        ))}
      </div>
      {timelineJobs.length === 0 ? (
        <div>No chartable jobs found.</div>
      ) : (
        <>
          <div
            data-testid="job-timeline-scroll"
            onScroll={onTimelineScroll}
            style={{
              border: `1px solid ${theme.colors.border.weak}`,
              borderRadius: theme.shape.radius.default,
              padding: 12,
              maxHeight: height,
              overflowY: 'auto',
              overflowX: 'auto',
              background: theme.colors.background.secondary,
            }}
          >
            <TimelineGrid queue={queue} jobs={timelineJobs} onOpenJob={onOpenJob} fixedRange={resolved} />
          </div>
          {loadingMore && (
            <div style={{ marginTop: 8, fontSize: 12, color: theme.colors.text.secondary }}>
              {`Loading more jobs... (${loadedCount}/${totalCount})`}
            </div>
          )}
          <div
            role="separator"
            aria-orientation="horizontal"
            aria-label="Resize timeline"
            onPointerDown={onResizeStart}
            onPointerMove={onResizeMove}
            onPointerUp={onResizeEnd}
            onPointerCancel={onResizeEnd}
            style={{
              height: RESIZE_HANDLE_HEIGHT,
              cursor: 'row-resize',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'center',
              userSelect: 'none',
              touchAction: 'none',
            }}
          >
            <div
              style={{
                width: 32,
                height: 3,
                borderRadius: 2,
                background: theme.colors.border.medium,
              }}
            />
          </div>
        </>
      )}
    </section>
  );
}

interface TimelineGridProps<T extends QueueJob> {
  queue?: QueueWindow;
  jobs: T[];
  onOpenJob: (job: T) => void;
  fixedRange: { from: number; to: number };
}

function TimelineGrid<T extends QueueJob>({ jobs, onOpenJob, fixedRange, queue }: TimelineGridProps<T>) {
  const theme = useTheme2();

  const minStart = fixedRange.from;
  const range = Math.max(queue ? 1 : TIMELINE_MIN_RANGE_SECONDS, fixedRange.to - fixedRange.from);
  const ticks = buildTicks(minStart, minStart + range);
  const endTime = (job: T) => job.endTime || queue?.asOf || effectiveEndTime(job);
  const visibleJobs = jobs.filter((job) => (job.startTime || job.submitTime) <= fixedRange.to && endTime(job) >= fixedRange.from);

  return (
    <div
      style={{
        display: 'grid',
        gridTemplateColumns: `${TIMELINE_LABEL_COLUMN_WIDTH}px minmax(${TIMELINE_MIN_WIDTH}px, 1fr)`,
        gap: '8px 12px',
        minWidth: TIMELINE_LABEL_COLUMN_WIDTH + TIMELINE_MIN_WIDTH + 12,
        alignItems: 'center',
      }}
    >
      <div />
      <div
        style={{
          display: 'flex',
          justifyContent: 'space-between',
          fontSize: 12,
          color: theme.colors.text.secondary,
          paddingBottom: 4,
        }}
      >
        {ticks.map((tick, index) => (
          <span key={`${tick}-${index}`}>{formatTimestamp(tick)}</span>
        ))}
      </div>
      {visibleJobs.map((job) => {
        const end = endTime(job);
        const start = queue && waitSeconds(job, queue.asOf) !== undefined ? job.submitTime : job.startTime;
        const rawLeftPct = ((start - minStart) / range) * 100;
        const leftPct = Math.max(0, rawLeftPct);
        const rawWidthPct = ((end - start) / range) * 100;
        const widthPct = Math.max(rawWidthPct - Math.max(0, -rawLeftPct), 1);
        const clampedWidthPct = Math.max(1, Math.min(widthPct, 100 - leftPct));
        const visibleStart = Math.max(minStart, start);
        const waited = Math.max(0, (job.startTime || end) - visibleStart);
        const waitPct = Math.min(100, 100 * waited / Math.max(1, Math.min(end, fixedRange.to) - visibleStart));
        const label = job.startTime ? buildBarLabel(job, widthPct) : `Pending · ${formatWait(end - job.submitTime)}`;
        return (
          <React.Fragment key={`${job.jobId}-${job.submitTime}`}>
            <div style={{ minWidth: 0 }}>
              <div style={{ fontWeight: 600, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>{job.jobId}</div>
              <div
                style={{
                  fontSize: 12,
                  color: theme.colors.text.secondary,
                  whiteSpace: 'nowrap',
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                }}
              >
                {job.name}
              </div>
            </div>
            <div
              style={{
                position: 'relative',
                height: 28,
                overflow: 'hidden',
                borderRadius: theme.shape.radius.default,
                background: theme.colors.action.hover,
              }}
            >
              <div
                data-testid="job-timeline-bar"
                style={{
                  position: 'absolute',
                  top: 2,
                  bottom: 2,
                  left: `${leftPct}%`,
                  width: `${clampedWidthPct}%`,
                  minWidth: 8,
                }}
              >
                <div
                  data-testid={`job-timeline-bar-${job.jobId}`}
                  data-state={job.state}
                  data-width-pct={widthPct.toFixed(2)}
                  data-label={label}
                  role="button"
                  tabIndex={0}
                  title={buildBarTitle(job, end, queue)}
                  onClick={() => onOpenJob(job)}
                  onKeyDown={(event) => {
                    if (event.key === 'Enter' || event.key === ' ') {
                      event.preventDefault();
                      onOpenJob(job);
                    }
                  }}
                  style={{
                    height: '100%',
                    borderRadius: theme.shape.radius.default,
                    background: getJobStateTimelineColor(job.state),
                    color: theme.colors.getContrastText(getJobStateTimelineColor(job.state)),
                    cursor: 'pointer',
                    display: 'flex',
                    alignItems: 'center',
                    padding: '0 8px',
                    fontSize: 12,
                    fontWeight: 500,
                    overflow: 'hidden',
                    whiteSpace: 'nowrap',
                    textOverflow: 'ellipsis',
                    boxSizing: 'border-box',
                  }}
                >
                  {queue && waitPct > 0 && (
                    <span aria-hidden="true" data-testid={`job-queue-wait-${job.jobId}`}
                      style={{ position: 'absolute', inset: 0, width: `${waitPct}%`, background: WAIT_PATTERN }} />
                  )}
                  <span style={{ position: 'relative' }}>{label}</span>
                </div>
              </div>
            </div>
          </React.Fragment>
        );
      })}
    </div>
  );
}
