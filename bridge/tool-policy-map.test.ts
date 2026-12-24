import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { canonicalToolName, classOf } from "./tool-policy-map.ts";

describe("tool policy classes", () => {
  it("classes SDK lowercase names and configured capitalized names alike", () => {
    for (const name of ["read", "Read", "write", "edit", "grep", "Grep", "find", "ls", "LS", "List"]) {
      assert.equal(classOf(name), "path", name);
    }
    assert.equal(classOf("bash"), "shell");
    assert.equal(classOf("Bash"), "shell");
  });

  it("classes URL, search, MCP and memory tools", () => {
    assert.equal(classOf("fetch_content"), "url");
    assert.equal(classOf("WebFetch"), "url");
    assert.equal(classOf("web_search"), "search");
    assert.equal(classOf("code_search"), "search");
    assert.equal(classOf("mcp"), "mcp");
    assert.equal(classOf("mcpScript"), "mcp");
    assert.equal(classOf("memory_query"), "memory");
    assert.equal(classOf("memory_write_page"), "memory");
  });

  it("classes any name it does not list as unlisted", () => {
    assert.equal(classOf("definitely_new_tool"), "unlisted");
    assert.equal(classOf(""), "unlisted");
  });

  it("maps SDK names to the canonical names the path rules use", () => {
    assert.equal(canonicalToolName("read"), "Read");
    assert.equal(canonicalToolName("find"), "Glob");
    assert.equal(canonicalToolName("ls"), "LS");
    assert.equal(canonicalToolName("fetch_content"), "WebFetch");
  });
});
