import { apiResponse, json } from "../../api";

type DatabaseEnvelope<T> = { data: T };

export async function databaseAPI<T>(path: string, init: RequestInit = {}): Promise<T> {
  const response = await apiResponse(path, init);
  const body = await response.json() as DatabaseEnvelope<T>;
  if (!body || !Object.prototype.hasOwnProperty.call(body, "data")) {
    throw new Error("数据库服务返回了无法识别的响应");
  }
  return body.data;
}

export const databaseJSON = (value: unknown) => json(value);
