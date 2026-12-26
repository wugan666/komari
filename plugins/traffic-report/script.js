"use strict";
// 流量日报、周报、月报。日期和发送时间都按北京时间算，和服务器时区无关。
const server = require("server");

const HOUR = 3600 * 1000;
const DAY = 24 * HOUR;
const OFFSET = 8 * HOUR;
const METRICS = { "traffic.up": "up", "traffic.down": "down" };

// 把时刻换成"用 UTC 方法读出来就是北京时间"的 Date。
const beijing = (ms) => new Date(ms + OFFSET);
const midnight = (year, month, day) => Date.UTC(year, month, day) - OFFSET;

function period(kind, now) {
  const d = beijing(now);
  const [y, m, day] = [d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate()];
  const today = midnight(y, m, day);
  if (kind === "monthly") return [midnight(y, m - 1, 1), midnight(y, m, 1)];
  if (kind === "weekly") {
    const monday = today - ((d.getUTCDay() + 6) % 7) * DAY;
    return [monday - 7 * DAY, monday];
  }
  return [today - DAY, today];
}

function dateText(ms) {
  return beijing(ms).toISOString().slice(0, 10);
}

function size(bytes) {
  const units = ["B", "KB", "MB", "GB", "TB", "PB"];
  let i = 0;
  while (bytes >= 1024 && i < units.length - 1) {
    bytes /= 1024;
    i++;
  }
  return bytes.toFixed(i ? 2 : 0) + " " + units[i];
}

const line = (use) => `↑ ${size(use.up)}  ↓ ${size(use.down)}  共 ${size(use.up + use.down)}`;

async function usage(ids, start, end) {
  const response = await server.call("public:queryMetrics", {
    metric_keys: Object.keys(METRICS),
    entity_ids: ids,
    start: new Date(start).toISOString(),
    end: new Date(end - 1).toISOString(),
    aggregation_by_metric: { "traffic.up": "sum", "traffic.down": "sum" },
    max_points: 10000,
  });
  const totals = new Map();
  for (const series of response.series || []) {
    const field = METRICS[series.metric_key];
    if (!field) continue;
    // 每个点是 [时间, 数值, 采样数]；没有采样的空桶不能当成 0。
    for (const [, value, count] of series.points || []) {
      if (value === null || !count) continue;
      const use = totals.get(series.entity_id) || { up: 0, down: 0 };
      use[field] += value;
      totals.set(series.entity_id, use);
    }
  }
  return totals;
}

const KINDS = {
  daily: { name: "流量日报", emoji: "📊" },
  weekly: { name: "流量周报", emoji: "📈" },
  monthly: { name: "流量月报", emoji: "📅" },
};

async function report(kind, config, now) {
  const nodes = await server.call("common:getNodes");
  // 选择机器这一项可能存成数组，也可能存成 JSON 文本。
  let chosen = config.nodes;
  if (typeof chosen === "string") chosen = JSON.parse(chosen || "[]");
  if (!Array.isArray(chosen)) chosen = [];
  const ids = Object.keys(nodes)
    .filter((id) => config.all_nodes === true || chosen.includes(id))
    .sort((a, b) => (nodes[a].weight || 0) - (nodes[b].weight || 0));
  if (!ids.length) return;

  const [start, end] = period(kind, now);
  const totals = await usage(ids, start, end);
  const sum = { up: 0, down: 0 };
  const lines = ids.map((id) => {
    const use = totals.get(id);
    if (!use) return `• ${nodes[id].name}：暂无数据`;
    sum.up += use.up;
    sum.down += use.down;
    return `• ${nodes[id].name}：${line(use)}`;
  });
  const last = dateText(end - DAY);
  const range = kind === "daily" ? last : `${dateText(start)} 至 ${last}`;
  await server.call("admin:sendNotification", {
    event: {
      event: KINDS[kind].name,
      emoji: KINDS[kind].emoji,
      time: new Date(now).toISOString(),
      message: [range, `合计：${line(sum)}`, "", ...lines].join("\n"),
    },
  });
}

async function tick() {
  const now = Date.now();
  const d = beijing(now);
  const config = await server.getConfig();
  const hour = Number(config.hour);
  if (d.getUTCHours() !== (Number.isInteger(hour) && hour >= 0 && hour <= 23 ? hour : 9)) return;
  const due = [];
  if (config.daily_enabled !== false) due.push("daily");
  if (config.weekly_enabled === true && d.getUTCDay() === 1) due.push("weekly");
  if (config.monthly_enabled === true && d.getUTCDate() === 1) due.push("monthly");
  for (const kind of due) {
    try {
      await report(kind, config, now);
    } catch (error) {
      console.error(KINDS[kind].name + "发送失败：" + String((error && error.message) || error));
    }
  }
}

function load() {
  server.cron("0 * * * *", tick);
}
