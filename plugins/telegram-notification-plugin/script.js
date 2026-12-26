"use strict";
// Telegram 通知渠道。渠道名 telegram 和设置项名称不能改：已保存的设置按它们查找。
const server = require("server");

const DEFAULT_ENDPOINT = "https://api.telegram.org/bot";
const MAX_LENGTH = 4000; // Telegram 单条上限 4096 个字符

const configuration = {
  type: "managed",
  name: "Telegram",
  data: [
    { key: "bot_token", name: "机器人 Token", type: "string", required: true, help: "向 @BotFather 申请机器人后得到" },
    { key: "chat_id", name: "Chat ID", type: "string", required: true, help: "接收通知的用户、群组或频道" },
    { key: "message_thread_id", name: "话题 ID", type: "string", help: "只有开了话题的群组才需要填" },
    { key: "endpoint", name: "接口地址", type: "string", required: true, default: DEFAULT_ENDPOINT, help: "一般不用改" },
  ],
};

// 按行切成多条，单行过长时硬切。
function split(text) {
  const parts = [];
  let current = "";
  for (let line of text.split("\n")) {
    while (line.length > MAX_LENGTH) {
      if (current) parts.push(current);
      current = "";
      parts.push(line.slice(0, MAX_LENGTH));
      line = line.slice(MAX_LENGTH);
    }
    if (current && current.length + 1 + line.length > MAX_LENGTH) {
      parts.push(current);
      current = line;
    } else {
      current = current ? current + "\n" + line : line;
    }
  }
  if (current.trim()) parts.push(current);
  return parts;
}

async function post(config, text, html) {
  const form = new URLSearchParams();
  form.set("chat_id", String(config.chat_id || ""));
  form.set("text", text);
  if (html) form.set("parse_mode", "HTML");
  if (config.message_thread_id) form.set("message_thread_id", String(config.message_thread_id));
  const token = String(config.bot_token || "");
  let response;
  try {
    response = await fetch(String(config.endpoint || DEFAULT_ENDPOINT) + token + "/sendMessage", {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      body: form.toString(),
    });
  } catch (error) {
    // 网络错误里会带完整网址，Token 不能进日志。
    const reason = String((error && error.message) || error);
    throw new Error("连接 Telegram 失败：" + (token ? reason.split(token).join("***") : reason));
  }
  const result = await response.json().catch(() => ({}));
  return { ok: response.status === 200 && result.ok === true, status: response.status, reason: String(result.description || "") };
}

async function send(notification, config) {
  const title = String(notification.title || "");
  const body = String(notification.message || "");
  if (!title && !body) throw new Error("通知内容为空");
  const parts = split((title ? "<b>" + title + "</b>\n" : "") + body);
  for (const part of parts) {
    let result = await post(config, part, true);
    // 机器名里有 < 之类的字符，或标签被切断时，改用纯文本再发一次。
    if (!result.ok && result.status === 400 && /parse entities/i.test(result.reason)) {
      result = await post(config, part.replace(/<\/?b>/g, ""), false);
    }
    if (!result.ok) throw new Error("Telegram 拒绝了通知：" + (result.reason || "HTTP " + result.status));
  }
}

function load() {
  server.registerNotificationChannel("telegram", configuration, send);
}
