#!/usr/bin/env python3
"""Normalize CMAPI's nullable OpenAPI 3.1 schemas for oapi-codegen v2.5.1.

The original downloaded specification remains unchanged in openapi.json.
Fail on unsupported unions rather than silently generating incorrect models.
"""
import json
import pathlib
import subprocess
import tempfile

HERE = pathlib.Path(__file__).resolve().parent


def normalize(value):
    if isinstance(value, list):
        return [normalize(item) for item in value]
    if not isinstance(value, dict):
        return value
    result = {key: normalize(item) for key, item in value.items()}
    types = result.get("type")
    if isinstance(types, list):
        non_null = [item for item in types if item != "null"]
        if len(non_null) != 1 or "null" not in types:
            raise ValueError(f"unsupported type union: {types}")
        result["type"] = non_null[0]
        result["nullable"] = True
    alternatives = result.get("anyOf")
    if alternatives and any(item.get("type") == "null" for item in alternatives):
        non_null = [item for item in alternatives if item.get("type") != "null"]
        if len(non_null) != 1:
            raise ValueError(f"unsupported nullable anyOf: {alternatives}")
        del result["anyOf"]
        result["allOf"] = non_null
        result["nullable"] = True
    return result


if __name__ == "__main__":
    spec = normalize(json.loads((HERE / "openapi.json").read_text()))
    spec["openapi"] = "3.0.3"
    # Jackson JsonNode represents arbitrary JSON, not just JSON objects.
    spec["components"]["schemas"]["JsonNode"] = {
        "x-go-type": "json.RawMessage",
    }
    with tempfile.TemporaryDirectory(prefix="cmpapi-codegen-") as directory:
        normalized = pathlib.Path(directory) / "openapi.json"
        normalized.write_text(json.dumps(spec))
        subprocess.run(
            ["go", "run", "github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.5.1",
             "--config", "oapi-codegen.yaml", str(normalized)],
            cwd=HERE, check=True,
        )
