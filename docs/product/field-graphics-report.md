# Informe gráfico/GPU de Field

**Estado:** primera fase implementada en la rama de trabajo; pendiente de validación CI y revisión antes de integrarse en `main`.  
**Comando:** `soptraz graphics-report [--json]`.

## Alcance de esta primera fase

El informe realiza un inventario local y de solo lectura de los adaptadores gráficos y metadatos básicos publicados por la plataforma:

| Sistema | Fuente | Datos iniciales |
|---|---|---|
| Linux | DRM/sysfs | Dispositivo asociado al nodo DRM, IDs PCI cuando existen, nombre de producto si el driver lo publica, driver de kernel y versión de módulo cuando está disponible |
| macOS | API pública Metal (`MTLCopyAllDevices`) | Nombre lógico del dispositivo, presencia en Metal y estado de memoria unificada cuando el SDK/API lo expone |
| Windows | SetupAPI / Configuration Manager (clase Display) | Adaptadores PnP presentes, nombre, fabricante, IDs PCI extraídos de Hardware IDs, proveedor/versión del driver y código de problema PnP cuando está disponible |

No se publica una identidad persistente del adaptador. El informe no recopila seriales, RegistryEntryID, rutas de dispositivos, IDs de instancia PnP, BSD names ni nombres de procesos.

## Integración inicial con pc-check

El inventario se incorpora al informe común de `pc-check` y a la vista Desktop, además de estar disponible mediante `graphics-report`. Los códigos PnP no nulos de Windows pueden generar un hallazgo de revisión gráfica y pasos de triage; una fuente parcial/no disponible queda como cobertura desconocida. El informe evita elevar la severidad por la mera presencia de un adaptador.

## Qué no afirma todavía

- La enumeración no demuestra cuál GPU está utilizando una aplicación o sesión.
- La presencia de un driver enlazado o paquete instalado no demuestra aceleración efectiva.
- No se consulta utilización global, actividad por motor, consumo global de VRAM, frecuencia, potencia ni temperatura de GPU.
- Windows SetupAPI es inventario PnP; no reemplaza a DXGI ni demuestra feature levels o uso de Direct3D.
- Linux sysfs no garantiza que todos los drivers publiquen IDs PCI o versión; los dispositivos no PCI, como algunos SoC, conservan nombre/driver si la fuente los expone.
- Metal indica que el dispositivo está disponible mediante la API; no demuestra que Metal sea el renderer activo de cada aplicación. La enumeración Metal no identifica por sí sola al fabricante: una eGPU de terceros no debe etiquetarse como Apple.

El contrato representa la aceleración como `unknown` hasta incorporar una fuente que pruebe estado de renderizado/renderer activo. Un valor ausente no se convierte en cero, falso ni estado saludable.

## Límites de seguridad

No ejecuta `glxinfo`, `vulkaninfo`, `system_profiler`, `nvidia-smi`, `dxdiag` ni shells. No instala ni cambia controladores/ICD, no solicita elevación, no modifica sysfs/registro/firmware, no crea carga gráfica y no realiza benchmarks. No ofrece un puntaje genérico de salud GPU.

## Siguientes incrementos

1. **Renderer y APIs realmente disponibles:** fuentes públicas específicas por SO, separando runtime detectado, renderer activo y características anunciadas.
2. **Telemetría por ámbito:** Linux DRM fdinfo cuando el driver publique contadores; Windows DXGI/PDH con presupuesto de memoria y motor bien delimitados; macOS Metal limitado al proceso que consulta.
3. **Evidencia de fallos:** GPU reset/hang, TDR y eventos gráficos, con privacidad y límites.
4. **Correlación temporal:** unir muestras GPU con proceso, CPU/RAM, presión de memoria, térmica y eventos solo cuando timestamp y ámbito sean comparables.
5. **Siguiente fase:** identificar renderer activo y características reales de las APIs, separadas de la mera enumeración de dispositivos.

CI en máquinas virtuales valida compilación, contrato y fixtures; no acredita aceleración, rendimiento ni telemetría real de una GPU física.
