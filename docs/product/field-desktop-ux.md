# Experiencia de escritorio de SOPTRAZ Field

**Estado:** dirección de producto y contrato de UX inicial; no implica que la aplicación de escritorio esté implementada.

## Objetivo

Field debe sentirse como una herramienta de trabajo diario del técnico, no como una terminal envuelta en una ventana. La interfaz prioriza el diagnóstico local, la lectura de evidencias y la selección guiada de utilidades. Conserva la CLI portable para pendrive y para entornos donde no exista un runtime gráfico compatible.

La referencia visual y de flujo es la aplicación de escritorio de [Generador de Catálogos De La Buena](https://github.com/JavierGrecco/Generador-de-Catalogo-De-La-Buena/tree/feature/desktop-app-macos-windows): jerarquía sencilla, fondo claro y descansado, verde profundo para identidad, secciones ordenadas, acciones primarias explícitas, resultados visibles y operaciones pesadas ejecutadas sin bloquear la ventana. Se toman esos principios de experiencia, no su identidad comercial, recursos gráficos ni su implementación Tkinter.

## Decisión tecnológica

- **Host:** Wails v3, aplicación Go nativa que presenta una UI web dentro del WebView del sistema.
- **Interfaz:** React + TypeScript + Vite, como ya establece la estrategia tecnológica del repositorio.
- **Núcleo:** Go y los módulos existentes. La interfaz consume servicios tipados; no vuelve a implementar diagnósticos ni umbrales.
- **Comunicación:** bindings de Wails en memoria; no abrir un servidor HTTP o un puerto localhost para hablar con la propia aplicación.
- **Distribución:** binarios de escritorio separados por SO/arquitectura, con el modo CLI disponible como alternativa portable.

Wails expone métodos de servicios Go al frontend mediante bindings generados y llamadas asíncronas. Los assets del frontend se incorporan al ejecutable de producción. Se deberá fijar una versión exacta del framework y de Node/Vite en los manifiestos antes de activar los builds de release.

Fuentes técnicas:
- [Instalación y requisitos de Wails v3](https://v3.wails.io/quick-start/installation/)
- [Primera aplicación, servicios y bindings](https://v3.wails.io/quick-start/first-app/)
- [Anuncio de Wails v3.1.0 y estado experimental de builds sin CGO](https://wails.io/blog/wails-v3-1-released/)

La matriz de plataforma deberá validar Windows con WebView2, macOS con WebKit y Linux con GTK/WebKitGTK de la distribución destino. La GUI no debe convertirse en requisito para ejecutar SOPTRAZ Field: cuando falte el runtime gráfico o la distribución Linux no cumpla los requisitos, la CLI continuará disponible. Los builds experimentales sin CGO de Wails no se adoptarán como workaround de macOS; primero se validan las builds estándar y sus toolchains en los runners nativos.

## Lenguaje visual

La primera versión utilizará una identidad propia de SOPTRAZ basada en la referencia:

| Token | Valor inicial | Uso |
|---|---|---|
| Fondo | `#F4F6F3` | Lienzo general |
| Superficie | `#FFFFFF` | Paneles y tarjetas |
| Verde principal | `#1E4A2E` | Marca, navegación activa y acción primaria |
| Texto | `#202820` | Títulos y contenido |
| Texto secundario | `#667066` | Metadatos y ayuda |
| Borde | `#DDE5DC` | Separación discreta |
| Área de resultado | `#FBFCFA` | Evidencia e informes |

Los estados críticos, advertencias, información y datos desconocidos tendrán etiquetas además de color; el estado de captura nunca se inferirá a partir del valor por defecto de un campo. El tema oscuro podrá añadirse después de validar contraste, estados y escalado en los tres sistemas.

Tipografía: pila nativa del sistema con fallback sans-serif. No distribuir fuentes externas sin revisar y documentar sus licencias. Iconos simples y consistentes; evitar ilustraciones decorativas que reduzcan densidad útil para el técnico.

## Estructura principal

La ventana de inicio debe orientar la tarea y no presentar un panel lleno de gráficos sin contexto.

1. **Barra lateral:** Resumen, Equipo, Almacenamiento, Dispositivos, Eventos, Procesos y servicios, Red e Informes. Las áreas no soportadas en el host se muestran como no disponibles, no como si tuvieran datos.
2. **Cabecera de equipo:** sistema operativo, versión, arquitectura y estado de captura local. No mostrar identidad sensible del equipo por defecto.
3. **Acción principal:** “Ejecutar diagnóstico local”. Invoca el mismo caso de uso que `soptraz pc-check`; no ejecuta comandos shell ni crea una segunda implementación.
4. **Resumen de estado:** “requiere revisión”, “captura incompleta” o “sin señales prioritarias en esta captura”. Nunca declarar que el equipo está sano.
5. **Tarjetas de recursos:** RAM, volúmenes, batería/alimentación y estado térmico, cada una con su disponibilidad y procedencia.
6. **Hallazgos:** severidad, evidencia, fecha/fuente cuando exista y siguiente comprobación sugerida. La UI no diagnostica una causa raíz que el módulo no haya confirmado.
7. **Actividad reciente:** última captura, informes y sesiones locales, sin subir datos ni incluir secretos.

En ventanas de menor tamaño, la navegación pasa a un menú compacto y las tarjetas se apilan. La ventana de escritorio debe respetar escalado DPI, navegación por teclado, foco visible, lectores de pantalla y preferencia de movimiento reducido.

## Comportamiento operativo

- Los diagnósticos se ejecutan en el backend con timeouts y límites propios. La UI permanece receptiva y expone progreso, cancelación cuando el caso de uso la soporte, errores y estado final.
- Mientras una operación depende de una selección o archivo, se deshabilitan solo los controles que podrían invalidarla; el estado y el motivo quedan visibles.
- Una captura parcial conserva los datos válidos y muestra exactamente qué fuente falló, fue limitada o no está soportada.
- Los informes especializados abren el detalle completo; el resumen general no reemplaza SMART, Event Log, inventario o reportes de dispositivos.
- Las acciones de escritura/reparación no se habilitan en esta etapa. Cuando existan, la UI presentará precondiciones, riesgo, impacto, respaldo, reversibilidad y verificación, y pedirá aprobación explícita antes de ejecutar.
- La UI solicitará IDs de acción y parámetros tipados. Nunca enviará líneas de shell, scripts PowerShell o comandos generados por IA.
- Los datos permanecerán locales salvo una sincronización explícita Field → Hub que se implemente con el contrato de privacidad y auditoría.

## Secuencia de implementación

### Etapa 1 — Shell de escritorio y resumen local

- Crear un entrypoint separado `cmd/soptraz-desktop`; no reemplazar `cmd/soptraz`.
- Añadir `frontend/` React + TypeScript + Vite y un host Wails aislado.
- Extraer el caso de uso de `pc-check` a un paquete compartido para que CLI y escritorio consuman el mismo flujo.
- Exponer un servicio Go de lectura con resumen del host y ejecución del diagnóstico inicial.
- Incorporar la navegación visual, estados de captura, resultados y accesibilidad descritos arriba.
- Mantener el build CLI y sus comandos sin dependencias del WebView.

### Etapa 2 — Herramientas de uso diario

Conectar pantallas especializadas reutilizando los casos de uso existentes: almacenamiento/SMART, inventario físico, errores de dispositivos, eventos del sistema, batería, temperatura, procesos y servicios. Cada vista conservará la cobertura declarada por su adaptador y los límites del contrato.

### Etapa 3 — Sesiones y procedimientos

Integrar sesiones de intervención, informes exportables, checklist, planes de diagnóstico y aprobaciones. Las operaciones mutantes seguirán bloqueadas hasta que el supervisor seguro, la verificación de artefactos, la auditoría y la reversión estén cerrados.

### Etapa 4 — Distribución y piloto

Validar builds nativos y experiencia real en Windows, macOS Intel/Apple Silicon y Linux seleccionado; comprobar arranque, DPI, rutas de datos, WebView, cierre inesperado, registro técnico y funcionamiento offline. La CLI se conserva como plan de continuidad.

## Criterios de aceptación de la primera versión

- Un técnico puede iniciar `pc-check` desde la ventana sin abrir una terminal.
- La ventana no se congela mientras se recolectan las fuentes.
- Cada métrica distingue valor, unidad y estado de disponibilidad; desconocido no aparece como cero.
- El estado general coincide con el contrato `pccheck.Report`.
- La aplicación no hace mutaciones ni pruebas de red activas al ejecutar el diagnóstico inicial.
- Los informes y errores quedan en rutas locales claramente identificadas.
- La CLI sigue compilando y funcionando independientemente de Wails.
- CI prueba el frontend y los paquetes/backend desktop sin retirar la matriz existente del núcleo Go.
