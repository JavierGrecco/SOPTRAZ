# Modelo operativo de integración de herramientas Field

**Estado:** diseño de implementación; no declara herramientas externas como ejecutables dentro de SOPTRAZ.  
**Documentos relacionados:** [estrategia de integración](integration-strategy.md), [paquetes offline](offline-tool-bundles.md) y [ADR-0023](../decisions/ADR-0023-offline-tool-distribution.md).  
**Objetivo:** hacer que Field resuelva problemas cotidianos reutilizando software probado y concentrando el desarrollo propio en la orquestación, seguridad, evidencia y experiencia técnica.

## 1. Principio de producto

El técnico no necesita diez implementaciones propias de inventario, SMART, análisis de red o procesos. Necesita un lugar coherente desde el que pueda elegir el problema, ejecutar una prueba reconocida, entender el resultado, asociarlo a un caso y decidir el siguiente paso.

Por lo tanto, Field se compone de:

- **Herramientas especializadas upstream:** realizan la inspección/operación de su dominio.
- **Adaptadores SOPTRAZ:** validan disponibilidad, compatibilidad, argumentos, permisos, resultado y errores.
- **Orquestación SOPTRAZ:** ordena pruebas, evita repetirlas sin necesidad y conserva el contexto del caso.
- **Evidencia SOPTRAZ:** guarda fuente, resultado original limitado, normalización, fecha, equipo, intervención y confianza.
- **UI e informes SOPTRAZ:** muestran qué se hizo, qué significa, qué no se pudo comprobar y qué recomienda el técnico.

No copiar motores completos para luego mantener dos versiones del mismo algoritmo. No ocultar los nombres/versiones de las herramientas upstream.

## 2. Paquetes funcionales de Field

| Paquete | Problemas que ayuda a resolver | Motor preferido | Resultado para el técnico |
|---|---|---|---|
| Inventario y contexto | Qué equipo es, SO/build, software, servicios, procesos, red local, dispositivos | osquery + APIs nativas complementarias | ficha técnica con cobertura y datos faltantes |
| Almacenamiento | Disco lento, degradación, SMART, NVMe, espacio y volúmenes | smartmontools + APIs nativas de volúmenes | estado de salud, atributos, errores y límites de acceso |
| Red | Sin conectividad, DNS, ruta, latencia, pérdida o bajo throughput | APIs nativas + MTR + iperf2; Wireshark/TShark solo a demanda | separar enlace local, gateway, DNS, ruta, peer y rendimiento |
| Windows avanzado | Inicio, procesos, handles, archivos bloqueados, conexiones y firmas | System Informer como alternativa de código abierto, condicionada a revisión del driver | abrir la herramienta adecuada con contexto y guía |
| Recuperación | Equipo que no inicia, partición o datos dañados | Ventoy + SystemRescue + Rescuezilla | procedimiento/medio de rescate separado de la app |
| Intervención e informe | Diagnóstico repetible, prueba de hipótesis y entrega al cliente | SOPTRAZ | timeline, hallazgos, evidencias, recomendaciones e informe |

La tabla describe el catálogo objetivo, no capacidades ya entregadas.

## 3. Primer recorrido real que debe demostrar el producto

**Caso:** “la computadora está lenta y el usuario dice que a veces se congela”.

1. Field crea una intervención local y registra el equipo.
2. El paquete de inventario ejecuta el perfil aprobado de osquery y guarda versión/cobertura/resultado.
3. El paquete de almacenamiento ejecuta smartctl en lectura si detecta un disco compatible y los permisos lo permiten.
4. Las métricas nativas de sistema completan RAM/CPU/espacio cuando el origen está disponible. No se inventan datos térmicos o SMART faltantes.
5. SOPTRAZ correlaciona señales y propone pruebas siguientes; no afirma causalidad a partir de una sola métrica.
6. El técnico revisa la evidencia, agrega notas y exporta un informe local sin secretos.
7. La intervención se conserva para comparar la próxima visita.

Una utilidad ausente no bloquea toda la intervención: se registra `unavailable` y se explica cómo instalarla desde la fuente oficial o seguir una alternativa compatible.

## 4. Orden de trabajo por dependencias

### Trabajo paralelo inmediato
- Fijar contrato ToolDescriptor/ToolProfile y Evidence v1, reutilizando los contratos actuales en lugar de crear un segundo sistema.
- Crear el registro de herramientas con estados: `planned`, `available`, `verified`, `unsupported`, `blocked`, `deprecated`.
- Definir query packs de osquery y el parser de salida JSON.
- Definir perfiles `smartctl-read-health` (solo lectura) y códigos de salida; nunca confundir bits de advertencia con error de invocación.
- Crear fixtures anonimizados de resultados upstream y pruebas del normalizador.
- Definir el perfil iperf2 para pruebas de peer consentidas, con duración y transferencia máximas.
- Verificar licencias, firmas, releases y matrices de plataforma.

### Puertas de seguridad antes de ejecución automática
- M1.4: raíz TUF de producción, confianza provisionada y política temporal/anti-rollback aceptada.
- M1.5: runner directo sin shell, handle/identidad revalidada por plataforma, entorno mínimo, timeout, cancelación de árbol, cuotas de salida y auditoría.
- Materializador: política y pruebas por SO; no habilitar Windows mientras no cierre sus puertas nativas.
- Revisión independiente de seguridad y laboratorio con equipo real.

### Primera habilitación
1. osquery standalone con un conjunto pequeño de consultas aprobadas.
2. smartctl lectura JSON en dispositivos compatibles.
3. iperf2 bajo demanda con peer confirmado.
4. System Informer como herramienta Windows candidata al pack, solo después de auditar driver/kernel, firma, permisos y funciones online. Sysinternals queda excluido por no redistribución.
5. Herramientas de captura y rescate en fases posteriores y con confirmación explícita.

## 5. Reglas de comportamiento seguro

- Solo perfiles incluidos y versionados por SOPTRAZ; no SQL libre, comandos personalizados ni macros de shell.
- El modelo de IA no redacta ni cambia argv/perfiles. Solo puede explicar resultados ya validados.
- Un diagnóstico se identifica por herramienta, perfil, versión, plataforma y parámetros no sensibles.
- Salidas limitadas por bytes/filas/tiempo; se guarda un resumen y solo evidencia necesaria.
- Datos de usuarios, rutas, nombres de cuenta, identificadores, procesos y redes se marcan para revisión/redacción antes de exportar.
- Pruebas activas de red requieren aviso visible; nunca se ejecuta un benchmark de ancho de banda en segundo plano.
- No lanzar self-tests destructivos, escrituras, optimizadores, limpiadores ni acciones de mantenimiento desde un perfil read-only.
- La ausencia de una señal significa `unknown` o `unavailable`, nunca `healthy`.
- Cada operación externa registra versión, origen, exit code, duración, límites alcanzados y error tipado.
- Las herramientas que no puedan ser distribuidas legalmente se abren/enlazan desde la fuente oficial; SOPTRAZ no las copia a su instalador.

## 6. Qué evitar construir desde cero

No implementar un clon propio de:
- base de datos de tablas de hardware/software/procesos que ya expone osquery;
- lector SMART alternativo mientras smartmontools resuelve el dispositivo;
- motor de throughput de red cuando iperf2 ya lo hace;
- explorador profundo de procesos/handles de Windows cuando System Informer y las APIs nativas cubren el caso;
- boot manager, clonador o distribución Live que ya existe en Ventoy/SystemRescue/Rescuezilla.

Sí implementar cuando corresponda:
- adaptadores de APIs nativas para señales faltantes;
- normalización explicable y no destructiva;
- deduplicación y orden de pruebas;
- workflow de intervención, evidencia, auditoría, reporte y UX;
- compatibilidad, permisos y recuperación alrededor de cada integración.

## 7. Distribución offline completa

La entrega no se considera completa si la aplicación solo sabe descargar los binarios. Field debe recibir Core + Tool Pack por plataforma, con dependencias, perfiles, licencias, fuentes necesarias, SBOM, documentación y actualizaciones importables por USB. El uso sin Internet después de reiniciar requiere resolver [Issue #121](https://github.com/JavierGrecco/SOPTRAZ/issues/121); no se reemplazará la evidencia temporal TUF con el reloj local.

## 8. Condición de “integrada”

Una integración solo se mueve a **integrada** cuando:
1. existe upstream concreto y release fijada;
2. licencia y derechos de distribución/uso están documentados;
3. artefacto firmado/procedencia autenticados (o instalación externa oficial documentada si no se redistribuye);
4. perfil/contrato con capacidades y límites aprobado;
5. adaptador real conectado al runner o a API estable;
6. parser probado contra salidas reales y cambios de versión;
7. pruebas por SO/arquitectura y laboratorio satisfactorias;
8. intervención/auditoría/informe conservan evidencia y errores;
9. el usuario puede ver cuando la utilidad falta, no es compatible o requiere privilegios.

Un fixture, una guía, un manifiesto o un botón visual no cumplen esta condición.

