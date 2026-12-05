import type { Request } from "express";

export interface User {
  id: number;
  name: string;
}

export type ID = string | number;

export const enum Color {
  Red,
  Green,
}

declare module "lib" {
  export function f(): void;
}

@Component({
  selector: "app",
})
export abstract class Base {}

export function find(users: User[], id: ID): User | undefined {
  return users.find((u) => u.id === id);
}
