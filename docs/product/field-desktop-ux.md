# Experiencia de escritorio de SOPTRAZ Field

**Estado:** prototipo ejecutable Wails v3 + React/TypeScript en PR #142 (no integrado en `main`). Incluye Resumen, Diagnóstico integral, Actividad de procesos/equipo, Orientación técnica, Centro de seguridad y un panel de Mantenimiento Windows de solo lectura. Las pantallas especializadas de discos, red y Toolbox, el empaquetado y los instaladores firmados siguen pendientes.

## Objetivo

Field debe sentirse como una estación de trabajo para diagnóstico técnico, no como una terminal envuelta en una ventana ni como un tablero genérico lleno de gráficos. La interfaz debe ayudar a decidir qué revisar, mostrar evidencias y dejar claro qué puede y qué no puede hacer cada módulo.

La aplicación de escritorio de [Generador de Catálogos De La Buena](https://github.com/JavierGrecco/Generador-de-Catalogo-De-La-Buena/tree/feature/desktop-app-macos-windows) sirve como referencia de experiencia: jerarquía clara, pasos visibles, controles sencillos, resultados entendibles y operaciones largas ejecutadas sin congelar la ventana. SOPTRAZ adopta esos principios de usabilidad, pero tendrá una identidad visual propia, más técnica y adecuada a diagnóstico, almacenamiento, dispositivos y recuperación. No hereda colores, marca, iconos ni recursos comerciales de la referencia.

La CLI portable debe continuar funcionando aunque no exista interfaz gráfica, WebView o runtime de escritorio compatible.

## Decisión tecnológica

- **Host:** Wails v3.
- **Interfaz:** React + TypeScript + Vite.
- **Núcleo:** Go y los módulos de diagnóstico existentes.
- **Comunicación:** bindings tipados de Wails en memoria; no abrir un servidor HTTP o un puerto localhost para comunicar la propia aplicación.
- **Distribución:** binarios de escritorio separados por sistema operativo y arquitectura, conservando la CLI como alternativa portable.

La UI presenta datos y coordina interacciones; no vuelve a implementar reglas, umbrales, parsers o diagnósticos. CLI y Desktop deben consumir los mismos casos de uso del núcleo Go. Las versiones exactas del framework y las herramientas de frontend deberán fijarse en manifiestos antes de activar builds de distribución.

La matriz nativa debe validar Windows con WebView2, macOS con WebKit y Linux con GTK/WebKitGTK en la distribución elegida. La GUI no será requisito para ejecutar Field. Las builds experimentales sin CGO de Wails no se adoptarán como atajo para incompatibilidades de macOS o Linux.

## Identidad visual de SOPTRAZ

La interfaz representará una estación técnica moderna: precisa, sobria, legible y con alta densidad útil sin saturación. Se propone un tema claro por defecto, superficies limpias y una navegación azul grafito. El azul eléctrico identifica la acción principal; el cian se reserva para selección o información secundaria. Los colores de severidad se mantienen consistentes en todas las pantallas.

| Token | Valor inicial | Función |
|---|---|---|
| Fondo de aplicación | `#F3F6FA` | Lienzo y espacios de trabajo |
| Superficie | `#FFFFFF` | Paneles, tarjetas y tablas |
| Navegación grafito | `#14243A` | Barra lateral y navegación principal |
| Navegación secundaria | `#294B6C` | Secciones y estados de hover |
| Azul de acción | `#2586E8` | Botón primario, enlaces y foco |
| Cian de acento | `#22D3C5` | Selección, datos auxiliares y actividad |
| Texto principal | `#172536` | Títulos y datos |
| Texto secundario | `#53677F` | Ayuda, metadatos y contexto |
| Borde | `#DFE6EE` | Separación de superficies |
| Fondo de evidencia | `#F8FAFC` | Logs, resultados y contenido técnico |
| Correcto | `#17865B` | Captura completa o verificación confirmada |
| Atención | `#B7791F` | Advertencia o revisión necesaria |
| Crítico | `#C43D4D` | Condición crítica confirmada por la fuente |
| Desconocido | `#53677F` | Fuente sin datos, no soportada o no concluyente |

Los colores nunca reemplazan el texto: cada estado tendrá etiqueta, icono y descripción accesible. "Desconocido", "parcial" y "no soportado" no se mostrarán como valores normales ni como ceros. Una interfaz oscura podrá añadirse después de validar contraste, legibilidad de tablas y estados en cada sistema.

### Tipografía e iconografía

- Utilizar la pila tipográfica nativa del sistema con fallback sans-serif.
- Mantener números, unidades, fechas y códigos técnicos alineados y fáciles de comparar.
- Usar iconografía lineal consistente, con etiquetas visibles para acciones importantes.
- Evitar fuentes, iconos o recursos externos sin revisar sus licencias.
- Reservar animaciones para indicar transiciones o progreso; respetar movimiento reducido del sistema.

## Estructura principal

La pantalla inicial debe responder tres preguntas: qué equipo estoy revisando, qué se encontró y qué puedo revisar a continuación.

1. **Barra lateral grafito:** Resumen, Equipo, Almacenamiento, Dispositivos, Eventos, Procesos y servicios, Red e Informes. Una capacidad no disponible en el host permanece identificada como no soportada o pendiente.
2. **Cabecera del equipo:** plataforma, versión, arquitectura y estado de la última captura. La identidad sensible del host no aparece por defecto.
3. **Acción primaria:** "Ejecutar diagnóstico local". Invoca el mismo caso de uso que `soptraz pc-check`; no ejecuta una lista de comandos shell desde la interfaz.
4. **Resumen general:** "Requiere revisión", "Captura incompleta" o "Sin señales prioritarias en esta captura". Nunca afirmar que un equipo está sano.
5. **Panel de recursos:** RAM, volúmenes, batería/alimentación y estado térmico, siempre con unidad, hora, fuente y cobertura.
6. **Hallazgos:** severidad, evidencia disponible, fuente, fecha y siguiente comprobación sugerida. Una señal no se presenta como causa raíz si el módulo no la confirmó.
7. **Actividad e informes:** capturas recientes, archivos generados y sesiones locales, con controles para abrir o exportar cada resultado.

En ventanas pequeñas, la navegación se compacta y las tarjetas se apilan. El diseño debe conservar teclado, foco visible, lectores de pantalla, escalado DPI y adaptación a pantallas HiDPI.

## Comportamiento operativo

- Las tareas se ejecutan en Go con timeouts y límites propios. La interfaz permanece receptiva y muestra progreso, cancelación cuando el caso de uso la soporte, advertencias y resultado final.
- Se deshabilitan solo los controles que podrían invalidar los datos de una tarea en curso; el motivo queda visible.
- Las capturas parciales conservan datos válidos y explican qué fuente falló, fue limitada o no está soportada.
- Las pantallas especializadas abren el informe completo; el resumen no sustituye los detalles SMART, inventario físico, Event Log o códigos PnP.
- No se habilitan operaciones de escritura o reparación en esta primera etapa. Las futuras acciones exigirán precondiciones, riesgo, impacto, respaldo, reversibilidad, verificación y aprobación explícita.
- La interfaz solicita IDs de acción y parámetros tipados. Nunca envía comandos libres, scripts PowerShell o instrucciones ejecutables generadas por IA.
- Los datos permanecen locales salvo una sincronización explícita Field → Hub, con contrato de privacidad y auditoría.

## Relación con el diagnóstico existente

La primera pantalla reutilizará el contrato `pccheck.Report`, con la misma evaluación conservadora que consume la CLI. Los bloques de resumen representarán:

- Host y recursos básicos.
- Memoria y volúmenes.
- Procesos y servicios.
- Batería y térmica.
- Errores de dispositivos PnP.
- Eventos del sistema.
- Hallazgos ordenados por severidad y estado de cobertura.

El informe debe preservar los estados parciales y las notas interpretativas. No añadirá un score visual universal de "salud del PC" ni comparará equipos con hardware distinto sin una base justificada.

## Secuencia de implementación

### Etapa 1 — Núcleo compartido y shell de escritorio

- **Implementado en PR #142:** entrypoint Wails independiente en `desktop/`, frontend React/TypeScript/Vite y bindings Go tipados; no reemplaza `cmd/soptraz`.
- **Implementado en PR #142:** PC Check reutilizado por CLI/Desktop, ejecutado fuera del hilo de UI con ID de trabajo, consulta de estado, cancelación y retención acotada en memoria.
- **Implementado en PR #142:** vistas Resumen, Diagnóstico integral, Actividad de procesos/equipo, Orientación técnica, Centro de seguridad y Mantenimiento Windows de solo lectura. El panel de mantenimiento reutiliza el catálogo de servicios por build y el inventario de inicio; expone riesgos, perfiles relacionados, orientación general de uso, cobertura y límites sin aplicar cambios. También incluye perfiles empresariales locales versionados y consultas read-only de postura/evidencia Windows.
- **Validación previa del shell:** CI #1540 7/7 y Desktop #211 4/4 sobre `fc27c31e1ba6698bba891addd3f918a421945dae`. La integración de Actividad de procesos es posterior y requiere su propia matriz CI; ninguna de estas matrices valida instaladores firmados ni experiencia en hardware real.
- **Pendiente:** vistas operativas de mantenimiento, discos, red, toolbox, actividad agregada del equipo, informes exportables y sesiones; accesibilidad/end-to-end con usuarios y empaquetado/firmas nativas.
- La CLI sigue funcionando sin depender de Wails, WebView o frontend.

### Etapa 2 — Herramientas diarias

Conectar pantallas reutilizando los módulos existentes: almacenamiento e identificación física, SMART, errores de dispositivos, eventos, batería, térmica, procesos, servicios y conectividad. Cada pantalla reflejará la matriz real de cobertura por sistema operativo.

### Etapa 3 — Sesiones y procedimientos

Integrar sesiones, informes exportables, checklist, planes de diagnóstico y aprobaciones. Las operaciones mutantes seguirán bloqueadas hasta cerrar supervisor seguro, autenticidad de artefactos, auditoría y reversión.

### Etapa 4 — Distribución y piloto

Validar builds nativos y uso real en Windows, macOS Intel/Apple Silicon y distribuciones Linux seleccionadas. Comprobar arranque, DPI, rutas de datos, WebView, cierre inesperado, registro técnico y operación offline.

## Criterios de aceptación de la primera versión

- El técnico inicia el diagnóstico desde una ventana, sin abrir una terminal.
- La ventana no se congela durante la recolección.
- Cada dato presenta unidad, fuente y estado de disponibilidad; desconocido no se convierte en cero.
- El resumen coincide con `pccheck.Report` y con la CLI.
- El diagnóstico inicial no realiza mutaciones ni pruebas de red activas.
- Los informes y errores quedan en rutas locales identificables.
- La CLI se compila y funciona sin Wails ni dependencias del frontend.
- CI valida frontend, host desktop y núcleo Go en sus matrices correspondientes.
