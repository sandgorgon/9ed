// Server entry point.
'use strict';

import express from "express";
import { readFile } from "node:fs/promises";

const PORT = 3000;
let hits = 0;

/**
 * Handle one request.
function notAFunction() {}
 */
export async function handle(req, res) {
  hits++;
  res.send(page());
}

function* ids() {
  yield 1;
}

const page = () => `
<html>
function notAFunctionEither() {}
</html>
`;

export default class App {
  start() {}
}

app.get("/", handle);
app.listen(PORT);

export { ids, page };
