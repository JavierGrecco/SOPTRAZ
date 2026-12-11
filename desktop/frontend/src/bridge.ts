import { SecurityCenterBinding } from "../bindings/github.com/JavierGrecco/SOPTRAZ/desktop/internal/bindings";
import type { SecurityCenterJob, SecurityCenterRequest } from "./types";

interface SecurityCenterAPI {
  StartSecurityCenter(request: SecurityCenterRequest): Promise<SecurityCenterJob>;
  GetSecurityCenterJob(id: string): Promise<SecurityCenterJob>;
  CancelSecurityCenter(id: string): Promise<void>;
}

const nativeBinding = SecurityCenterBinding as unknown as SecurityCenterAPI;

export const securityCenterAPI: SecurityCenterAPI = {
  StartSecurityCenter: (request) => nativeBinding.StartSecurityCenter(request),
  GetSecurityCenterJob: (id) => nativeBinding.GetSecurityCenterJob(id),
  CancelSecurityCenter: (id) => nativeBinding.CancelSecurityCenter(id),
};
