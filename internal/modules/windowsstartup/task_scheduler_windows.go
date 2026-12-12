//go:build windows

package windowsstartup

import (
	"context"
	"errors"
	"runtime"

	ole "github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
)

const (
	taskEnumHidden     = int32(1)
	taskTriggerBoot    = int32(8)
	taskTriggerLogon   = int32(9)
	maxTriggersPerTask = 256
	rpcEChangedMode    = uintptr(0x80010106)
	sFalse             = uintptr(1)
)

func inspectTaskScheduler(ctx context.Context) ([]ScheduledTask, int, int, int, bool, []Warning) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, 0, 0, false, []Warning{{
			Code:    "startup_task_scheduler_interrupted",
			Message: "La consulta de tareas programadas se interrumpió antes de comenzar.",
		}}
	}

	// COM apartments are thread-affine. Every interface call and Release stays
	// on the locked OS thread until its matching CoUninitialize.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	initialized, err := initializeTaskSchedulerCOM()
	if err != nil {
		return nil, 0, 0, 0, false, []Warning{{
			Code:    "startup_task_com_unavailable",
			Message: "No se pudo inicializar COM para consultar el Programador de tareas; esa fuente permanece desconocida.",
		}}
	}
	if initialized {
		defer ole.CoUninitialize()
	}

	unknown, err := oleutil.CreateObject("Schedule.Service")
	if err != nil {
		return nil, 0, 0, 0, false, []Warning{{
			Code:    "startup_task_service_unavailable",
			Message: "No se pudo abrir el servicio local del Programador de tareas; esa fuente permanece desconocida.",
		}}
	}
	service, err := unknown.IDispatch(ole.IID_IDispatch)
	unknown.Release()
	if err != nil {
		return nil, 0, 0, 0, false, []Warning{{
			Code:    "startup_task_service_interface_unavailable",
			Message: "El servicio del Programador de tareas no expuso la interfaz esperada; esa fuente permanece desconocida.",
		}}
	}
	defer service.Release()

	connectResult, err := oleutil.CallMethod(service, "Connect")
	if connectResult != nil {
		_ = connectResult.Clear()
	}
	if err != nil {
		return nil, 0, 0, 0, false, []Warning{{
			Code:    "startup_task_service_connect_failed",
			Message: "No se pudo conectar con el Programador de tareas local; no se intentó iniciar ni reconfigurar el servicio.",
		}}
	}

	root, err := taskSchedulerCallObject(service, "GetFolder", `\`)
	if err != nil {
		return nil, 0, 0, 0, false, []Warning{{
			Code:    "startup_task_root_unavailable",
			Message: "No se pudo consultar la carpeta raíz del Programador de tareas; las tareas permanecen desconocidas.",
		}}
	}

	tasks := make([]ScheduledTask, 0)
	warnings := make([]Warning, 0)
	warningSeen := make(map[string]struct{})
	addWarning := func(item Warning) {
		if item.Code == "" {
			return
		}
		if _, exists := warningSeen[item.Code]; exists {
			return
		}
		warningSeen[item.Code] = struct{}{}
		warnings = append(warnings, item)
	}
	foldersInspected := 0
	tasksInspected := 0
	unclassifiedTasks := 0
	taskItemsVisited := 0
	truncated := false
	queue := []*ole.IDispatch{root}

	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			truncated = true
			addWarning(Warning{
				Code:    "startup_task_scheduler_interrupted",
				Message: "La consulta de tareas programadas se interrumpió; el resultado es parcial.",
			})
			break
		}
		if foldersInspected >= MaxTaskSchedulerFolders {
			truncated = true
			addWarning(Warning{
				Code:    "startup_task_folder_limit",
				Message: "Se alcanzó el límite de carpetas del Programador de tareas; el inventario es parcial.",
			})
			break
		}

		folder := queue[0]
		queue = queue[1:]
		if folder == nil {
			continue
		}
		foldersInspected++

		taskCollection, taskErr := taskSchedulerCallObject(folder, "GetTasks", taskEnumHidden)
		if taskErr != nil {
			addWarning(Warning{
				Code:    "startup_task_folder_read_failed",
				Message: "No se pudo enumerar una carpeta del Programador de tareas; su contenido permanece desconocido.",
			})
		} else {
			taskCount, countErr := taskSchedulerCollectionCount(taskCollection)
			if countErr != nil {
				addWarning(Warning{
					Code:    "startup_task_collection_count_unavailable",
					Message: "No se pudo obtener el tamaño de una colección de tareas; esa parte permanece desconocida.",
				})
			} else {
				remaining := MaxTaskSchedulerItems - taskItemsVisited
				if taskCount > remaining {
					taskCount = remaining
					truncated = true
					addWarning(Warning{
						Code:    "startup_task_item_limit",
						Message: "Se alcanzó el límite de tareas inspeccionadas; el inventario es parcial.",
					})
				}
				for index := 1; index <= taskCount; index++ {
					taskItemsVisited++
					if err := ctx.Err(); err != nil {
						truncated = true
						addWarning(Warning{
							Code:    "startup_task_scheduler_interrupted",
							Message: "La inspección de tareas se interrumpió; el resultado es parcial.",
						})
						break
					}
					task, itemErr := taskSchedulerIndexedObject(taskCollection, index)
					if itemErr != nil {
						unclassifiedTasks++
						addWarning(Warning{
							Code:    "startup_task_item_unavailable",
							Message: "No se pudo consultar una tarea registrada; se continúa con las demás.",
						})
						continue
					}
					tasksInspected++
					entry, relevant, classified, taskWarnings := inspectScheduledTask(task)
					task.Release()
					for _, item := range taskWarnings {
						addWarning(item)
					}
					if !classified {
						unclassifiedTasks++
					}
					if relevant {
						if len(tasks) >= MaxScheduledTasks {
							truncated = true
							addWarning(Warning{
								Code:    "startup_task_report_limit",
								Message: "Se alcanzó el límite de tareas de inicio incluidas en el informe.",
							})
							break
						}
						tasks = append(tasks, entry)
					}
				}
			}
			taskCollection.Release()
		}
		if taskItemsVisited >= MaxTaskSchedulerItems {
			truncated = true
			folder.Release()
			break
		}
		if ctx.Err() != nil {
			folder.Release()
			break
		}

		subfolders, folderErr := taskSchedulerCallObject(folder, "GetFolders", int32(0))
		if folderErr != nil {
			addWarning(Warning{
				Code:    "startup_task_subfolders_unavailable",
				Message: "No se pudo enumerar una o más subcarpetas del Programador de tareas; la cobertura es parcial.",
			})
		} else {
			subfolderCount, countErr := taskSchedulerCollectionCount(subfolders)
			if countErr != nil {
				addWarning(Warning{
					Code:    "startup_task_subfolder_count_unavailable",
					Message: "No se pudo obtener el tamaño de una colección de subcarpetas; esa parte permanece desconocida.",
				})
			} else {
				for index := 1; index <= subfolderCount; index++ {
					if foldersInspected+len(queue) >= MaxTaskSchedulerFolders {
						truncated = true
						addWarning(Warning{
							Code:    "startup_task_folder_limit",
							Message: "Se alcanzó el límite de carpetas del Programador de tareas; el inventario es parcial.",
						})
						break
					}
					child, itemErr := taskSchedulerIndexedObject(subfolders, index)
					if itemErr != nil {
						addWarning(Warning{
							Code:    "startup_task_subfolder_unavailable",
							Message: "No se pudo consultar una subcarpeta del Programador de tareas.",
						})
						continue
					}
					queue = append(queue, child)
				}
			}
			subfolders.Release()
		}
		folder.Release()
	}

	for _, remainingFolder := range queue {
		if remainingFolder != nil {
			remainingFolder.Release()
		}
	}
	return tasks, foldersInspected, tasksInspected, unclassifiedTasks, truncated, warnings
}

// initializeTaskSchedulerCOM accepts S_OK and S_FALSE as successful
// initialization. If the current thread is already in an incompatible
// apartment, it makes one STA attempt before failing closed.
func initializeTaskSchedulerCOM() (bool, error) {
	err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED)
	if err == nil || oleHRESULT(err) == sFalse {
		return true, nil
	}
	if oleHRESULT(err) == rpcEChangedMode {
		err = ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED)
		if err == nil || oleHRESULT(err) == sFalse {
			return true, nil
		}
	}
	return false, err
}

func oleHRESULT(err error) uintptr {
	var comErr *ole.OleError
	if !errors.As(err, &comErr) {
		return 0
	}
	return comErr.Code()
}

func inspectScheduledTask(task *ole.IDispatch) (ScheduledTask, bool, bool, []Warning) {
	warnings := make([]Warning, 0)
	entry := ScheduledTask{TriggersComplete: true}

	name, err := taskSchedulerStringProperty(task, "Name")
	if err != nil || name == "" {
		return entry, false, false, []Warning{{
			Code:    "startup_task_name_unavailable",
			Message: "Se omitió una tarea cuyo nombre no pudo consultarse.",
		}}
	}
	entry.Name = name

	enabled, enabledErr := taskSchedulerBoolProperty(task, "Enabled")
	if enabledErr == nil {
		entry.TaskEnabled = enabled
		entry.TaskEnabledKnown = true
	} else {
		warnings = append(warnings, Warning{
			Code:    "startup_task_enabled_unavailable",
			Message: "No se pudo consultar el estado habilitado de una o más tareas.",
		})
	}

	definition, err := taskSchedulerGetObject(task, "Definition")
	if err != nil {
		entry.TriggersComplete = false
		return entry, false, false, append(warnings, Warning{
			Code:    "startup_task_definition_unavailable",
			Message: "No se pudo leer la definición de una tarea; sus triggers permanecen desconocidos.",
		})
	}
	defer definition.Release()

	triggers, err := taskSchedulerGetObject(definition, "Triggers")
	if err != nil {
		entry.TriggersComplete = false
		return entry, false, false, append(warnings, Warning{
			Code:    "startup_task_triggers_unavailable",
			Message: "No se pudo consultar la colección de triggers de una tarea.",
		})
	}
	defer triggers.Release()

	count, err := taskSchedulerCollectionCount(triggers)
	if err != nil {
		entry.TriggersComplete = false
		return entry, false, false, append(warnings, Warning{
			Code:    "startup_task_trigger_count_unavailable",
			Message: "No se pudo obtener el número de triggers de una tarea.",
		})
	}
	if count > maxTriggersPerTask {
		count = maxTriggersPerTask
		entry.TriggersComplete = false
		warnings = append(warnings, Warning{
			Code:    "startup_task_trigger_limit",
			Message: "Una tarea supera el límite de triggers inspeccionados; sus contadores son parciales.",
		})
	}

	for index := 1; index <= count; index++ {
		trigger, itemErr := taskSchedulerIndexedObject(triggers, index)
		if itemErr != nil {
			entry.TriggersComplete = false
			warnings = append(warnings, Warning{
				Code:    "startup_task_trigger_unavailable",
				Message: "No se pudo consultar uno o más triggers de una tarea.",
			})
			continue
		}

		triggerType, typeErr := taskSchedulerIntProperty(trigger, "Type")
		if typeErr != nil {
			entry.TriggersComplete = false
			warnings = append(warnings, Warning{
				Code:    "startup_task_trigger_type_unavailable",
				Message: "No se pudo identificar el tipo de uno o más triggers.",
			})
			trigger.Release()
			continue
		}

		switch triggerType {
		case taskTriggerBoot:
			entry.BootTriggerCount++
		case taskTriggerLogon:
			entry.LogonTriggerCount++
		default:
			trigger.Release()
			continue
		}

		triggerEnabled, triggerEnabledErr := taskSchedulerBoolProperty(trigger, "Enabled")
		if triggerEnabledErr != nil {
			entry.TriggersComplete = false
			warnings = append(warnings, Warning{
				Code:    "startup_task_trigger_enabled_unavailable",
				Message: "No se pudo consultar si uno o más triggers de inicio están habilitados.",
			})
		} else if triggerEnabled {
			if triggerType == taskTriggerBoot {
				entry.EnabledBootTriggerCount++
			} else {
				entry.EnabledLogonTriggerCount++
			}
		}
		trigger.Release()
	}

	entry.BootTriggerEnabledKnown = entry.TriggersComplete
	entry.LogonTriggerEnabledKnown = entry.TriggersComplete
	relevant := entry.BootTriggerCount > 0 || entry.LogonTriggerCount > 0
	return entry, relevant, entry.TriggersComplete, warnings
}

func taskSchedulerCallObject(object *ole.IDispatch, method string, args ...interface{}) (*ole.IDispatch, error) {
	value, err := oleutil.CallMethod(object, method, args...)
	if err != nil {
		if value != nil {
			_ = value.Clear()
		}
		return nil, err
	}
	return taskSchedulerDispatchFromVariant(value)
}

func taskSchedulerGetObject(object *ole.IDispatch, property string) (*ole.IDispatch, error) {
	value, err := oleutil.GetProperty(object, property)
	if err != nil {
		if value != nil {
			_ = value.Clear()
		}
		return nil, err
	}
	return taskSchedulerDispatchFromVariant(value)
}

func taskSchedulerIndexedObject(collection *ole.IDispatch, index int) (*ole.IDispatch, error) {
	value, err := oleutil.GetProperty(collection, "Item", int32(index))
	if err != nil {
		if value != nil {
			_ = value.Clear()
		}
		return nil, err
	}
	return taskSchedulerDispatchFromVariant(value)
}

func taskSchedulerDispatchFromVariant(value *ole.VARIANT) (*ole.IDispatch, error) {
	if value == nil {
		return nil, errors.New("empty COM object result")
	}
	defer value.Clear()
	switch value.VT {
	case ole.VT_DISPATCH:
		dispatch := value.ToIDispatch()
		if dispatch == nil {
			return nil, errors.New("nil COM dispatch")
		}
		dispatch.AddRef()
		return dispatch, nil
	case ole.VT_UNKNOWN:
		unknown := value.ToIUnknown()
		if unknown == nil {
			return nil, errors.New("nil COM unknown")
		}
		return unknown.IDispatch(ole.IID_IDispatch)
	default:
		return nil, errors.New("unexpected COM object type")
	}
}

func taskSchedulerCollectionCount(collection *ole.IDispatch) (int, error) {
	value, err := oleutil.GetProperty(collection, "Count")
	if err != nil {
		if value != nil {
			_ = value.Clear()
		}
		return 0, err
	}
	if value == nil {
		return 0, errors.New("empty COM count")
	}
	defer value.Clear()
	switch value.VT {
	case ole.VT_I4, ole.VT_INT:
		switch number := value.Value().(type) {
		case int32:
			if number >= 0 {
				return int(number), nil
			}
		case int:
			if number >= 0 {
				return number, nil
			}
		}
	case ole.VT_UI4:
		if number, ok := value.Value().(uint32); ok {
			if number > uint32(MaxTaskSchedulerItems) {
				return MaxTaskSchedulerItems + 1, nil
			}
			return int(number), nil
		}
	}
	return 0, errors.New("unexpected COM collection count type")
}

func taskSchedulerStringProperty(object *ole.IDispatch, property string) (string, error) {
	value, err := oleutil.GetProperty(object, property)
	if err != nil {
		if value != nil {
			_ = value.Clear()
		}
		return "", err
	}
	if value == nil {
		return "", errors.New("empty COM string")
	}
	defer value.Clear()
	if value.VT != ole.VT_BSTR {
		return "", errors.New("unexpected COM string type")
	}
	return value.ToString(), nil
}

func taskSchedulerBoolProperty(object *ole.IDispatch, property string) (bool, error) {
	value, err := oleutil.GetProperty(object, property)
	if err != nil {
		if value != nil {
			_ = value.Clear()
		}
		return false, err
	}
	if value == nil {
		return false, errors.New("empty COM boolean")
	}
	defer value.Clear()
	if value.VT != ole.VT_BOOL {
		return false, errors.New("unexpected COM boolean type")
	}
	result, ok := value.Value().(bool)
	if !ok {
		return false, errors.New("invalid COM boolean")
	}
	return result, nil
}

func taskSchedulerIntProperty(object *ole.IDispatch, property string) (int32, error) {
	value, err := oleutil.GetProperty(object, property)
	if err != nil {
		if value != nil {
			_ = value.Clear()
		}
		return 0, err
	}
	if value == nil {
		return 0, errors.New("empty COM integer")
	}
	defer value.Clear()
	if value.VT != ole.VT_I4 {
		return 0, errors.New("unexpected COM integer type")
	}
	result, ok := value.Value().(int32)
	if !ok {
		return 0, errors.New("invalid COM integer")
	}
	return result, nil
}
