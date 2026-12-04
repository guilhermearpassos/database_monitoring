import React, { useMemo, useState } from 'react';
import { css } from '@emotion/css';
import { GrafanaTheme2 } from '@grafana/data';
import { useStyles2, useTheme2 } from '@grafana/ui';
import { DeadlockItem } from './types';

const getStyles = (theme: GrafanaTheme2) => ({
  wrapper: css`
    background: ${theme.colors.background.canvas};
    border: 1px solid ${theme.colors.border.weak};
    border-radius: ${theme.shape.radius.default};
    padding: ${theme.spacing(1.5)};
    overflow-x: auto;
  `,
  hintRow: css`
    display: flex;
    justify-content: space-between;
    align-items: center;
    flex-wrap: wrap;
    gap: ${theme.spacing(1)};
    margin-bottom: ${theme.spacing(1)};
    font-size: ${theme.typography.bodySmall.fontSize};
    color: ${theme.colors.text.secondary};
  `,
  svg: css`
    display: block;
    width: 100%;
    min-width: 720px;
    height: auto;
  `,
  nodeGroup: css`
    cursor: pointer;
  `,
});

interface NodeBox {
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface GraphEdge {
  key: string;
  kind: 'owns' | 'waits';
  fromId: string;
  toId: string;
  label: string;
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  cx: number;
  cy: number;
  labelX: number;
  labelY: number;
  pillW: number;
  pillH: number;
}

interface PlacedPill {
  x: number;
  y: number;
  w: number;
  h: number;
}

function evalQuadBezier(x1: number, y1: number, cx: number, cy: number, x2: number, y2: number, t: number) {
  const mt = 1 - t;
  return {
    x: mt * mt * x1 + 2 * mt * t * cx + t * t * x2,
    y: mt * mt * y1 + 2 * mt * t * cy + t * t * y2,
  };
}

function pillsOverlap(a: PlacedPill, b: PlacedPill, padX = 8, padY = 6): boolean {
  return Math.abs(a.x - b.x) < (a.w + b.w) / 2 + padX && Math.abs(a.y - b.y) < (a.h + b.h) / 2 + padY;
}

function distributePortY(box: NodeBox, bandStart: number, bandEnd: number, index: number, total: number): number {
  if (total <= 1) {
    return box.y + box.h * ((bandStart + bandEnd) / 2);
  }
  const frac = bandStart + ((bandEnd - bandStart) * index) / (total - 1);
  return box.y + box.h * frac;
}

export function computeDeadlockGraphLayout(deadlock: DeadlockItem) {
  const procs = deadlock.processes ?? [];
  const resources = deadlock.resources ?? [];
  const rows = Math.max(procs.length, resources.length, 1);
  const nodeH = 112;
  const gapY = 36;
  const padY = 26;
  const svgH = Math.max(260, padY * 2 + rows * nodeH + (rows - 1) * gapY);
  const svgW = 940;

  const procW = 285;
  const resW = 265;
  const procX = 20;
  const resX = svgW - resW - 20;

  const procPos: Record<string, NodeBox> = {};
  const totalProcH = procs.length * nodeH + Math.max(0, procs.length - 1) * gapY;
  const procStartY = (svgH - totalProcH) / 2;
  procs.forEach((p, idx) => {
    procPos[p.id] = { x: procX, y: procStartY + idx * (nodeH + gapY), w: procW, h: nodeH };
  });

  // Key resource boxes uniquely even when SQL Server XML repeats the same resource id attribute.
  const resIdCounts: Record<string, number> = {};
  for (const r of resources) {
    resIdCounts[r.id] = (resIdCounts[r.id] || 0) + 1;
  }
  const resKeys = resources.map((r, idx) => (resIdCounts[r.id] > 1 ? `${r.id}#${idx}` : r.id));

  const resPos: Record<string, NodeBox> = {};
  const totalResH = resources.length * nodeH + Math.max(0, resources.length - 1) * gapY;
  const resStartY = (svgH - totalResH) / 2;
  resources.forEach((r, idx) => {
    resPos[resKeys[idx]] = { x: resX, y: resStartY + idx * (nodeH + gapY), w: resW, h: nodeH };
  });

  // Count per-node edge attachments so ports spread cleanly without piling on a single y.
  const procOwnsTotal: Record<string, number> = {};
  const procWaitsTotal: Record<string, number> = {};
  const pairKinds: Record<string, { owns: boolean; waits: boolean }> = {};

  resources.forEach((r, rIdx) => {
    const rKey = resKeys[rIdx];
    (r.owners ?? []).forEach((o) => {
      if (!procPos[o.process_id]) {
        return;
      }
      procOwnsTotal[o.process_id] = (procOwnsTotal[o.process_id] || 0) + 1;
      const pk = `${o.process_id}::${rKey}`;
      pairKinds[pk] = { owns: true, waits: pairKinds[pk]?.waits ?? false };
    });
    (r.waiters ?? []).forEach((w) => {
      if (!procPos[w.process_id]) {
        return;
      }
      procWaitsTotal[w.process_id] = (procWaitsTotal[w.process_id] || 0) + 1;
      const pk = `${w.process_id}::${rKey}`;
      pairKinds[pk] = { owns: pairKinds[pk]?.owns ?? false, waits: true };
    });
  });

  const procOwnsSeen: Record<string, number> = {};
  const procWaitsSeen: Record<string, number> = {};
  const edges: GraphEdge[] = [];

  resources.forEach((r, rIdx) => {
    const rKey = resKeys[rIdx];
    const rp = resPos[rKey];
    const owners = (r.owners ?? []).filter((o) => Boolean(procPos[o.process_id]));
    const waiters = (r.waiters ?? []).filter((w) => Boolean(procPos[w.process_id]));

    owners.forEach((o, idx) => {
      const pp = procPos[o.process_id];
      const pIdx = procOwnsSeen[o.process_id] || 0;
      procOwnsSeen[o.process_id] = pIdx + 1;

      const x1 = rp.x;
      const y1 = distributePortY(rp, 0.24, 0.44, idx, owners.length);
      const x2 = pp.x + pp.w;
      const y2 = distributePortY(pp, 0.24, 0.44, pIdx, procOwnsTotal[o.process_id] || 1);
      const label = `OWNS ${o.mode}`;
      const pillW = Math.max(78, label.length * 7.2 + 16);
      const pillH = 20;

      const pk = `${o.process_id}::${rKey}`;
      const hasBidirectional = Boolean(pairKinds[pk]?.owns && pairKinds[pk]?.waits);
      const isHorizontal = Math.abs(y2 - y1) < 25;
      let curveOffset = -14;
      if (hasBidirectional) {
        curveOffset = -26;
      } else if (isHorizontal) {
        curveOffset = (y1 + y2) / 2 < svgH / 2 ? -16 : 16;
      }

      const cx = (x1 + x2) / 2;
      const cy = (y1 + y2) / 2 + curveOffset;
      const mid = evalQuadBezier(x1, y1, cx, cy, x2, y2, 0.5);

      edges.push({
        key: `owns-${rKey}-${o.process_id}-${idx}`,
        kind: 'owns',
        fromId: rKey,
        toId: o.process_id,
        label,
        x1,
        y1,
        x2,
        y2,
        cx,
        cy,
        labelX: mid.x,
        labelY: mid.y,
        pillW,
        pillH,
      });
    });

    waiters.forEach((w, idx) => {
      const pp = procPos[w.process_id];
      const pIdx = procWaitsSeen[w.process_id] || 0;
      procWaitsSeen[w.process_id] = pIdx + 1;

      const x1 = pp.x + pp.w;
      const y1 = distributePortY(pp, 0.58, 0.78, pIdx, procWaitsTotal[w.process_id] || 1);
      const x2 = rp.x;
      const y2 = distributePortY(rp, 0.58, 0.78, idx, waiters.length);
      const label = w.request_type === 'convert' ? `CONVERT -> ${w.mode}` : `WAITS ${w.mode}`;
      const pillW = Math.max(78, label.length * 7.2 + 16);
      const pillH = 20;

      const pk = `${w.process_id}::${rKey}`;
      const hasBidirectional = Boolean(pairKinds[pk]?.owns && pairKinds[pk]?.waits);
      const isHorizontal = Math.abs(y2 - y1) < 25;
      let curveOffset = 14;
      if (hasBidirectional) {
        curveOffset = 26;
      } else if (isHorizontal) {
        curveOffset = (y1 + y2) / 2 < svgH / 2 ? -16 : 16;
      }

      const cx = (x1 + x2) / 2;
      const cy = (y1 + y2) / 2 + curveOffset;
      const mid = evalQuadBezier(x1, y1, cx, cy, x2, y2, 0.5);

      edges.push({
        key: `waits-${w.process_id}-${rKey}-${idx}`,
        kind: 'waits',
        fromId: w.process_id,
        toId: rKey,
        label,
        x1,
        y1,
        x2,
        y2,
        cx,
        cy,
        labelX: mid.x,
        labelY: mid.y,
        pillW,
        pillH,
      });
    });
  });

  // Pre-sample points along every edge so label placement prefers spots away from crossing lines.
  const sampledPaths = edges.map((e) => {
    const pts: Array<{ x: number; y: number }> = [];
    for (let i = 1; i <= 9; i++) {
      pts.push(evalQuadBezier(e.x1, e.y1, e.cx, e.cy, e.x2, e.y2, i / 10));
    }
    return pts;
  });

  // Place horizontal edges first (centered cleanly), then diagonal edges away from X-crossings.
  const placementOrder = edges
    .map((e, idx) => ({ idx, isDiagonal: Math.abs(e.y2 - e.y1) >= 25 }))
    .sort((a, b) => Number(a.isDiagonal) - Number(b.isDiagonal) || a.idx - b.idx)
    .map((x) => x.idx);

  const placedPills: PlacedPill[] = [];

  for (const eIdx of placementOrder) {
    const e = edges[eIdx];
    const isDiagonal = Math.abs(e.y2 - e.y1) >= 25;
    const minX = procX + procW + e.pillW / 2 + 10;
    const maxX = resX - e.pillW / 2 - 10;
    const minY = e.pillH / 2 + 6;
    const maxY = svgH - e.pillH / 2 - 6;

    const candidateTs = isDiagonal
      ? [0.28, 0.72, 0.22, 0.78, 0.36, 0.64, 0.18, 0.82, 0.5]
      : [0.5, 0.35, 0.65, 0.26, 0.74, 0.42, 0.58, 0.2, 0.8];

    let bestCandidate: { x: number; y: number; score: number } | null = null;

    for (let ci = 0; ci < candidateTs.length; ci++) {
      const t = candidateTs[ci];
      const pt = evalQuadBezier(e.x1, e.y1, e.cx, e.cy, e.x2, e.y2, t);
      const x = Math.min(maxX, Math.max(minX, pt.x));
      const y = Math.min(maxY, Math.max(minY, pt.y));
      const box: PlacedPill = { x, y, w: e.pillW, h: e.pillH };

      if (placedPills.some((p) => pillsOverlap(box, p))) {
        continue;
      }

      // Compute minimum clearance to other edges' curves so the pill avoids crossing arrows.
      let minLineDist = 120;
      for (let otherIdx = 0; otherIdx < sampledPaths.length; otherIdx++) {
        if (otherIdx === eIdx) {
          continue;
        }
        for (const op of sampledPaths[otherIdx]) {
          // Distance from point op to the pill rectangle
          const dx = Math.max(0, Math.abs(op.x - x) - e.pillW / 2);
          const dy = Math.max(0, Math.abs(op.y - y) - e.pillH / 2);
          const d = Math.hypot(dx, dy);
          if (d < minLineDist) {
            minLineDist = d;
          }
        }
      }

      // Compute minimum clearance to already-placed pills.
      let minPillDist = 120;
      for (const p of placedPills) {
        const dx = Math.max(0, Math.abs(p.x - x) - (p.w + e.pillW) / 2);
        const dy = Math.max(0, Math.abs(p.y - y) - (p.h + e.pillH) / 2);
        const d = Math.hypot(dx, dy);
        if (d < minPillDist) {
          minPillDist = d;
        }
      }

      const score = Math.min(minLineDist, 40) * 2.5 + Math.min(minPillDist, 40) * 1.5 - ci * 1.5;
      if (!bestCandidate || score > bestCandidate.score) {
        bestCandidate = { x, y, score };
      }
    }

    if (!bestCandidate) {
      // Fallback for dense graphs: nudge vertically until guaranteed overlap-free.
      const fallbackTs = [0.5, 0.3, 0.7, 0.22, 0.78];
      outer: for (let step = 1; step <= 12; step++) {
        for (const dir of [1, -1]) {
          for (const t of fallbackTs) {
            const pt = evalQuadBezier(e.x1, e.y1, e.cx, e.cy, e.x2, e.y2, t);
            const x = Math.min(maxX, Math.max(minX, pt.x));
            const y = Math.min(maxY, Math.max(minY, pt.y + dir * step * 26));
            const box: PlacedPill = { x, y, w: e.pillW, h: e.pillH };
            if (!placedPills.some((p) => pillsOverlap(box, p))) {
              bestCandidate = { x, y, score: 0 };
              break outer;
            }
          }
        }
      }
    }

    if (bestCandidate) {
      e.labelX = bestCandidate.x;
      e.labelY = bestCandidate.y;
    }
    placedPills.push({ x: e.labelX, y: e.labelY, w: e.pillW, h: e.pillH });
  }

  return { svgW, svgH, procPos, resPos, resKeys, edges, procs, resources };
}

function truncate(s: string, max: number): string {
  const clean = (s || '').replace(/\s+/g, ' ').trim();
  if (clean.length <= max) {
    return clean;
  }
  return `${clean.slice(0, max - 1)}…`;
}

export const DeadlockGraph: React.FC<{ deadlock: DeadlockItem }> = ({ deadlock }) => {
  const styles = useStyles2(getStyles);
  const theme = useTheme2();
  const [highlightedNodeId, setHighlightedNodeId] = useState<string | null>(null);

  const layout = useMemo(() => computeDeadlockGraphLayout(deadlock), [deadlock]);

  const ownsColor = theme.colors.success.text;
  const waitsColor = theme.colors.error.text;
  const primaryText = theme.colors.text.primary;
  const secondaryText = theme.colors.text.secondary;
  const bgSurface = theme.colors.background.primary;

  const toggleHighlight = (id: string) => {
    setHighlightedNodeId((prev) => (prev === id ? null : id));
  };

  return (
    <div className={styles.wrapper}>
      <div className={styles.hintRow}>
        <span>
          <strong>Interactive Wait-For Graph</strong> — click any Process or Resource node to isolate its lock edges
        </span>
        <span style={{ fontFamily: theme.typography.fontFamilyMonospace, fontSize: 11 }}>
          <span style={{ color: ownsColor }}>━━▶ OWNS lock</span>
          {'   '}
          <span style={{ color: waitsColor }}>╌╌▶ WAITS / CONVERTS</span>
        </span>
      </div>

      <svg className={styles.svg} viewBox={`0 0 ${layout.svgW} ${layout.svgH}`} role="img" aria-label="Deadlock wait-for graph">
        <defs>
          <marker id="dl-arrow-owns" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">
            <path d="M 0 1 L 10 5 L 0 9 z" fill={ownsColor} />
          </marker>
          <marker id="dl-arrow-waits" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">
            <path d="M 0 1 L 10 5 L 0 9 z" fill={waitsColor} />
          </marker>
        </defs>

        {/* Layer 1: Arrow curves rendered underneath all pills so no line slices through a label */}
        <g>
          {layout.edges.map((e) => {
            const focused = !highlightedNodeId || e.fromId === highlightedNodeId || e.toId === highlightedNodeId;
            const color = e.kind === 'owns' ? ownsColor : waitsColor;
            return (
              <path
                key={`path-${e.key}`}
                d={`M ${e.x1} ${e.y1} Q ${e.cx} ${e.cy} ${e.x2} ${e.y2}`}
                fill="none"
                stroke={color}
                strokeWidth={2}
                strokeDasharray={e.kind === 'waits' ? '6,4' : undefined}
                markerEnd={e.kind === 'owns' ? 'url(#dl-arrow-owns)' : 'url(#dl-arrow-waits)'}
                opacity={focused ? 1 : 0.2}
              />
            );
          })}
        </g>

        {/* Layer 2: Label pills rendered above all arrow curves */}
        <g>
          {layout.edges.map((e) => {
            const focused = !highlightedNodeId || e.fromId === highlightedNodeId || e.toId === highlightedNodeId;
            const color = e.kind === 'owns' ? ownsColor : waitsColor;
            return (
              <g key={`label-${e.key}`} opacity={focused ? 1 : 0.2}>
                <rect
                  x={e.labelX - e.pillW / 2}
                  y={e.labelY - e.pillH / 2}
                  width={e.pillW}
                  height={e.pillH}
                  rx={10}
                  fill={bgSurface}
                  stroke={color}
                  strokeWidth={1}
                />
                <text
                  x={e.labelX}
                  y={e.labelY + 4}
                  textAnchor="middle"
                  fill={color}
                  fontSize={10.5}
                  fontFamily={theme.typography.fontFamilyMonospace}
                  fontWeight={700}
                >
                  {e.label}
                </text>
              </g>
            );
          })}
        </g>

        {layout.procs.map((p) => {
          const pos = layout.procPos[p.id];
          if (!pos) {
            return null;
          }
          const selected = highlightedNodeId === p.id;
          const stroke = p.is_victim
            ? theme.colors.error.main
            : selected
              ? theme.colors.primary.text
              : theme.colors.primary.border;
          const fill = p.is_victim ? theme.colors.error.transparent : theme.colors.primary.transparent;

          return (
            <g
              key={p.id}
              className={styles.nodeGroup}
              data-testid={`deadlock-node-${p.id}`}
              onClick={() => toggleHighlight(p.id)}
            >
              <rect
                x={pos.x}
                y={pos.y}
                width={pos.w}
                height={pos.h}
                rx={6}
                fill={fill}
                stroke={stroke}
                strokeWidth={selected ? 2.5 : 1.5}
              />
              <text
                x={pos.x + 12}
                y={pos.y + 22}
                fill={primaryText}
                fontSize={13}
                fontWeight={700}
                fontFamily={theme.typography.fontFamilyMonospace}
              >
                SPID {p.spid}
              </text>
              {p.is_victim ? (
                <>
                  <rect x={pos.x + pos.w - 72} y={pos.y + 9} width={60} height={19} rx={3} fill={theme.colors.error.main} />
                  <text x={pos.x + pos.w - 42} y={pos.y + 22} textAnchor="middle" fill="#fff" fontSize={10} fontWeight={700}>
                    VICTIM
                  </text>
                </>
              ) : (
                <>
                  <rect x={pos.x + pos.w - 82} y={pos.y + 9} width={70} height={19} rx={3} fill={theme.colors.primary.shade} />
                  <text x={pos.x + pos.w - 47} y={pos.y + 22} textAnchor="middle" fill="#fff" fontSize={10} fontWeight={600}>
                    SURVIVOR
                  </text>
                </>
              )}
              <text x={pos.x + 12} y={pos.y + 42} fill={primaryText} fontSize={11.5}>
                {truncate(`${p.client_app} · ${p.login_name}`, 36)}
              </text>
              <text
                x={pos.x + 12}
                y={pos.y + 60}
                fill={secondaryText}
                fontSize={11}
                fontFamily={theme.typography.fontFamilyMonospace}
              >
                Wait: {p.wait_time_ms}ms · Log: {p.log_used.toLocaleString()}B
              </text>
              <text x={pos.x + 12} y={pos.y + 77} fill={secondaryText} fontSize={10.5}>
                {truncate(p.isolation_level, 36)}
              </text>
              <text
                x={pos.x + 12}
                y={pos.y + 98}
                fill={theme.colors.info.text}
                fontSize={10.5}
                fontFamily={theme.typography.fontFamilyMonospace}
              >
                {truncate(p.active_sql || p.input_buf, 38)}
              </text>
            </g>
          );
        })}

        {layout.resources.map((r, rIdx) => {
          const rKey = layout.resKeys[rIdx];
          const pos = layout.resPos[rKey];
          if (!pos) {
            return null;
          }
          const selected = highlightedNodeId === rKey;
          const typeLabel = `${r.type.replace(/lock$/i, '').toUpperCase()} LOCK`;
          const detailLine = r.index_name
            ? `Index: ${r.index_name}`
            : r.page_id
              ? `File ${r.file_id} : Page ${r.page_id}`
              : `HoBT: ${r.hobt_id || '-'}`;

          return (
            <g
              key={rKey}
              className={styles.nodeGroup}
              data-testid={`deadlock-node-${rKey}`}
              onClick={() => toggleHighlight(rKey)}
            >
              <rect
                x={pos.x}
                y={pos.y}
                width={pos.w}
                height={pos.h}
                rx={6}
                fill={theme.colors.warning.transparent}
                stroke={selected ? theme.colors.warning.text : theme.colors.warning.border}
                strokeWidth={selected ? 2.5 : 1.5}
              />
              <rect
                x={pos.x + 12}
                y={pos.y + 10}
                width={Math.max(76, typeLabel.length * 7 + 12)}
                height={18}
                rx={3}
                fill={theme.colors.warning.transparent}
                stroke={theme.colors.warning.border}
              />
              <text
                x={pos.x + 18}
                y={pos.y + 23}
                fill={theme.colors.warning.text}
                fontSize={10}
                fontWeight={700}
                fontFamily={theme.typography.fontFamilyMonospace}
              >
                {typeLabel}
              </text>
              <text
                x={pos.x + 12}
                y={pos.y + 48}
                fill={primaryText}
                fontSize={12.5}
                fontWeight={700}
                fontFamily={theme.typography.fontFamilyMonospace}
              >
                {truncate(r.short_object || r.object_name, 30)}
              </text>
              <text
                x={pos.x + 12}
                y={pos.y + 68}
                fill={primaryText}
                fontSize={11}
                fontFamily={theme.typography.fontFamilyMonospace}
              >
                {truncate(detailLine, 34)}
              </text>
              <text
                x={pos.x + 12}
                y={pos.y + 88}
                fill={secondaryText}
                fontSize={10.5}
                fontFamily={theme.typography.fontFamilyMonospace}
              >
                DB: {r.database || r.dbid || '-'} · Mode: {r.mode || '-'}
              </text>
            </g>
          );
        })}
      </svg>
    </div>
  );
};
